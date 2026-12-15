package services

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisLocationIndex struct {
	client *redis.Client
}

func NewRedisLocationIndex(client *redis.Client) *RedisLocationIndex {
	return &RedisLocationIndex{client: client}
}

func (r *RedisLocationIndex) UpdateDriverLocation(ctx context.Context, driverID string, location Location) error {
	cell, err := H3CellForLocation(location)
	if err != nil {
		return fmt.Errorf("convert driver coordinates to H3 cell: %w", err)
	}
	stateKey := driverLocationKey(driverID)
	previousCell, previousErr := r.client.HGet(ctx, stateKey, "cell").Result()
	if previousErr != nil && previousErr != redis.Nil {
		return fmt.Errorf("read previous driver cell: %w", previousErr)
	}
	cellID := cell.String()
	latitude := strconv.FormatFloat(location.Latitude, 'f', -1, 64)
	longitude := strconv.FormatFloat(location.Longitude, 'f', -1, 64)
	pipe := r.client.Pipeline()
	pipe.HSet(ctx, stateKey, "cell", cellID, "lat", latitude, "lng", longitude)
	pipe.Expire(ctx, stateKey, locationTTLSeconds*time.Second)
	pipe.SAdd(ctx, h3CellKey(cell), driverID)
	pipe.Expire(ctx, h3CellKey(cell), locationTTLSeconds*time.Second)
	pipe.GeoAdd(ctx, "drivers:active", &redis.GeoLocation{Name: driverID, Latitude: location.Latitude, Longitude: location.Longitude})
	pipe.Set(ctx, "driver:loc:"+driverID, "active", locationTTLSeconds*time.Second)
	if previousCell != "" && previousCell != cellID {
		pipe.SRem(ctx, h3CellKeyForID(previousCell), driverID)
	}
	_, err = pipe.Exec(ctx)
	if err != nil {
		return fmt.Errorf("write H3 driver location: %w", err)
	}
	return nil
}

func (r *RedisLocationIndex) Nearby(ctx context.Context, location Location, radiusMeters float64) ([]Candidate, error) {
	cells, err := h3SearchCells(location, radiusMeters)
	if err != nil {
		return nil, fmt.Errorf("cover search area with H3 cells: %w", err)
	}
	pipe := r.client.Pipeline()
	cellCommands := make([]*redis.StringSliceCmd, len(cells))
	for i, cell := range cells {
		cellCommands[i] = pipe.SMembers(ctx, h3CellKey(cell))
	}
	_, err = pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil, fmt.Errorf("query H3 driver cells: %w", err)
	}
	ids := make(map[string]map[string]struct{})
	for i, command := range cellCommands {
		members, commandErr := command.Result()
		if commandErr != nil && commandErr != redis.Nil {
			return nil, fmt.Errorf("read H3 cell members: %w", commandErr)
		}
		cellID := cells[i].String()
		for _, id := range members {
			if ids[id] == nil {
				ids[id] = make(map[string]struct{})
			}
			ids[id][cellID] = struct{}{}
		}
	}

	candidates := make(map[string]float64, len(ids))
	candidateLocations := make(map[string]Location, len(ids))
	if len(ids) > 0 {
		statePipe := r.client.Pipeline()
		stateCommands := make(map[string]*redis.SliceCmd, len(ids))
		for id := range ids {
			stateCommands[id] = statePipe.HMGet(ctx, driverLocationKey(id), "cell", "lat", "lng")
		}
		_, err = statePipe.Exec(ctx)
		if err != nil && err != redis.Nil {
			return nil, fmt.Errorf("read H3 driver positions: %w", err)
		}
		for id, command := range stateCommands {
			values, commandErr := command.Result()
			if commandErr != nil || len(values) != 3 || values[0] == nil || values[1] == nil || values[2] == nil {
				continue
			}
			cellID := fmt.Sprint(values[0])
			if _, indexed := ids[id][cellID]; !indexed {
				continue
			}
			lat, latErr := strconv.ParseFloat(fmt.Sprint(values[1]), 64)
			lng, lngErr := strconv.ParseFloat(fmt.Sprint(values[2]), 64)
			if latErr != nil || lngErr != nil {
				continue
			}
			distance := haversineMeters(location, Location{Latitude: lat, Longitude: lng})
			if distance <= radiusMeters {
				candidates[id] = distance
				candidateLocations[id] = Location{Latitude: lat, Longitude: lng}
			}
		}
	}

	if err := r.addLegacyGeoCandidates(ctx, location, radiusMeters, candidates, candidateLocations); err != nil {
		return nil, err
	}
	result := make([]Candidate, 0, len(candidates))
	for id, distance := range candidates {
		position := candidateLocations[id]
		result = append(result, Candidate{DriverID: id, DistanceMeters: distance, Latitude: position.Latitude, Longitude: position.Longitude})
	}
	return result, nil
}

func (r *RedisLocationIndex) addLegacyGeoCandidates(ctx context.Context, location Location, radiusMeters float64, candidates map[string]float64, candidateLocations map[string]Location) error {
	results, err := r.client.GeoRadius(ctx, "drivers:active", location.Longitude, location.Latitude, &redis.GeoRadiusQuery{
		Radius: radiusMeters, Unit: "m", WithDist: true, WithCoord: true, Sort: "ASC",
	}).Result()
	if err != nil {
		// Older Redis builds (and some compatible servers) do not implement
		// GEORADIUS_RO. The H3 index above is the primary location index, so a
		// missing legacy command means "no legacy candidates", not a failed
		// search.
		if strings.Contains(strings.ToLower(err.Error()), "unknown command") {
			return nil
		}
		return fmt.Errorf("query legacy driver Geo index: %w", err)
	}
	if len(results) == 0 {
		return nil
	}
	pipe := r.client.Pipeline()
	commands := make([]*redis.StringCmd, len(results))
	for i, result := range results {
		commands[i] = pipe.Get(ctx, "driver:loc:"+result.Name)
	}
	_, err = pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return fmt.Errorf("check legacy driver location freshness: %w", err)
	}
	for i, result := range results {
		if commands[i].Err() == nil && commands[i].Val() == "active" {
			if _, exists := candidates[result.Name]; !exists {
				candidates[result.Name] = result.Dist
				candidateLocations[result.Name] = Location{Latitude: result.Latitude, Longitude: result.Longitude}
			}
		}
	}
	return nil
}

var _ LocationIndex = (*RedisLocationIndex)(nil)
