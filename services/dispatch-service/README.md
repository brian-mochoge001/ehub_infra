# Dispatch Service

Driver discovery, ride lifecycle, delivery dispatch and places proxy for the eHub ecosystem. The service exposes the same logic over gRPC (`dispatch.DispatchService`) and HTTP/JSON for direct callers; the gateway is the normal HTTP entry point.

## Behavior

`POST /api/v1/dispatch/find-driver`

```json
{
  "lat": -1.2864,
  "lng": 36.8172,
  "service_type": "<vehicle_type_id>"
}
```

The service converts the pickup to Uber H3 resolution 9, queries an adaptive cell disk in Redis, verifies each driver's current cell and fresh location state, and applies exact Haversine distance filtering. The search starts with a 1 km `gridDisk` and expands to 2 km and then 3 km until it has enough eligible drivers for the requested limit; a dense pickup area therefore avoids scanning the whole 3 km area. During rollout it also reads the legacy Redis `drivers:active` Geo index and freshness keys. Candidates are then checked in Postgres for `status = 'online'` and the requested `vehicle_type_id`. It returns the closest eligible driver and an ETA in minutes. When `OSRM_URL` is configured, that ETA is the road duration from OSRM; otherwise it falls back to the straight-line estimate. An empty `driver_id` means no eligible driver was found.

Drivers can publish H3-indexed locations through `PUT /api/v1/dispatch/driver/location` with `{"lat": -1.2864, "lng": 36.8172}`. This endpoint requires an eHub HS256 session in the bearer header or `session_token` cookie and the `driver` role. It writes the H3 state and legacy Geo/freshness keys so old eHubGo consumers continue seeing those locations. H3 membership is kept fresh with a 45-second TTL.

Ride creation uses OSRM for the pickup -> dropoff road distance and duration when `OSRM_URL` is set, and returns the encoded route in `CreateTripResponse.polyline`. Delivery publish uses the same router for its pickup -> dropoff leg, so the published fare, the mirrored sub-order fee and the pre-checkout quote share one road-aware calculation. If OSRM is unset or unreachable, both paths succeed with the straight-line distance and their fallback duration (28 km/h for rides, 24 km/h for deliveries). Fares are always computed server-side from the resulting leg.

`rpc GetRoute` (exposed by the gateway as `GET /dispatch/route?from_lat=…&from_lng=…&to_lat=…&to_lng=…`) uses the same router for clients that need geometry before a trip exists or while a driver is navigating. It returns `distance_meters`, `duration_seconds` and the encoded polyline (precision 5). The route is public, like the other read-only discovery endpoints, because the consumer app previews a destination before creating a trip. The mobile apps decode it and draw it over OpenStreetMap raster tiles; the driver console also draws a driver -> pickup approach leg. If OSRM is not configured, the endpoint returns `Unavailable` and the apps keep the destination pin and straight-line ETA fallback.

Accepting a ride or delivery claims two short-lived Redis keys with `SET NX EX`: `dispatch:reservation:<kind>:<job>` and `dispatch:reservation:driver:<user>`. The job key rejects a concurrent accept of the same offer; the driver key rejects a courier accepting a ride and a delivery at the same time across replicas. The keys expire after 15 seconds and are released after the Postgres transaction, so a crashed request cannot strand a job. A Redis error fails open because the row lock and partial unique indexes remain the final authority; a reservation conflict maps to the existing ride/delivery conflict responses.

### H3-zone surge

The fare engine applies a live zone multiplier on top of the deterministic time-of-day peak. Demand is a Redis set per H3 resolution-9 pickup cell (`dispatch:surge:r9:demand:<cell>`); supply is the same live H3 driver-location set the finder uses. The multiplier is `1 + 0.2 × (demand / supply)`, capped at **1.8**, and stays at **1.0** when the cell has no online supply. A `dispatch:surge:r9:trip:<tripID>` mapping makes release idempotent.

A committed ride request records demand for its pickup cell; accept and cancel release it. The reaper releases demand for expired offers and re-records it when a stale accept is re-opened. Demand expires after 20 minutes, so a lost release cannot inflate a zone forever. Surge lookup is best-effort with a 250 ms timeout: a Redis or index failure prices at 1.0 rather than failing a booking. `CreateTrip` uses the multiplier, and `EstimateFare` / `GET /dispatch/estimate-fare` include it when optional pickup coordinates are supplied, so the quote matches the charge. The returned `FareBreakdown` carries `surge_multiplier` and `surge_surcharge`.

### Realtime offer and location push

Dispatch publishes best-effort events to Redis Pub/Sub. Offers go to `dispatch:events:driver:<driverID>` after the ride or delivery transaction commits, targeted at the eligible drivers the finder returned (up to 50 for rides). Live positions go to the separate `dispatch:events:driver:<driverID>:location` channel after both location stores accept the update, so a rider tracking a trip cannot receive the driver's offers for other customers.

The gateway exposes two Server-Sent Event streams:

- `GET /api/v1/gateway/dispatch/driver/stream` — driver role; pushes `ride_offer` and `delivery_offer` events.
- `GET /api/v1/gateway/dispatch/trips/:id/locations` — any party to the trip; calls `GetTrip` to authorize the caller, then pushes `driver_location` events. It returns `409` until a driver is assigned.

EventSource cannot set an `Authorization` header, so these two routes also accept `?token=<session JWT>`; every other route keeps header/cookie auth. The token can appear in gateway access logs when used in a URL, so browser clients should use a short-lived token or a dedicated stream ticket; the native driver app sends the bearer header instead. The stream sends a `: keep-alive` comment every 15 seconds. A Redis outage or dropped subscriber does not affect the booking path: the polled `ride-requests`, `delivery-requests` and task feeds remain the source of truth. The driver app subscribes to the offer stream and refreshes its authoritative feed on each offer event, with the existing five-second poll as recovery.

## Configuration

- `DATABASE_URL`: Postgres database containing the existing `drivers` and `vehicle_types` tables.
- `REDIS_URL`: Redis URL shared with the legacy location publisher; defaults to `redis://localhost:6379/0`.
- `JWT_SECRET`: same HS256 key as auth-service; defaults to the development key and must be changed outside development.
- `GO_ENV`: defaults to `development`; production mode rejects the development JWT secret.
- `PORT`: HTTP port; defaults to `9003`.
- `GRPC_PORT`: gRPC port; defaults to `9103`.
- `PLACES_PROVIDER`: `google` or `photon`. If unset, a configured `PHOTON_URL` selects Photon; otherwise Google Places is used.
- `GOOGLE_PLACES_API_KEY`: Google Places key when `PLACES_PROVIDER=google`.
- `PHOTON_URL`: Photon base URL (for example `http://localhost:2322` or a self-hosted instance). Required when Photon is selected, except in local development where it defaults to `http://localhost:2322`; the public `https://photon.komoot.io` demo is rate-limited.
- `PHOTON_COUNTRY_CODE`: two-letter country filter passed to Photon; defaults to `KE`.
- `OSRM_URL`: OSRM base URL (for example `http://localhost:5000`). When empty, ride pricing, delivery pricing and driver ETAs use the straight-line fallback, and `GET /dispatch/route` returns `Unavailable`.
- `OSRM_TIMEOUT_SECONDS`: per-route HTTP timeout; defaults to `3`.

The mobile tile URL is an app-side setting, not a dispatch setting: `EXPO_PUBLIC_OSM_TILE_URL` defaults to the public OpenStreetMap raster endpoint. Use a production tile provider or self-hosted tiles for real traffic and keep the OSM attribution visible.

The service exits at startup when either database or Redis is unavailable. Existing eHubGo publishers remain supported through the legacy Geo fallback; move driver clients to the authenticated location endpoint to populate H3 cells. Keep both services on the same Redis instance during migration.

Photon responses do not have a stable details endpoint, so the service encodes the selected feature into the opaque `place_id` and `GetPlace` decodes it locally. That keeps autocomplete and the subsequent details call consistent without an extra cache or provider.

## Run

```powershell
go run .
go test ./...
go vet ./...
```

The H3 cell index improves candidate lookup locality and correctness. Telemetry and discovery use resolution 9 with an adaptive 1-3 km `gridDisk`; old resolution-8 keys expire with the 45-second location TTL. Accept reservations are enforced with Redis `SET NX EX` around the Postgres transaction, while the partial unique indexes remain the final authority. Live demand/supply is now a bounded H3-zone surge, and offers plus driver positions are pushed over gateway SSE streams; the polled feeds remain the recovery path. When `OSRM_URL` is not configured, ETA and both the ride and delivery priced legs remain straight-line approximations. The remaining geo gap is persisted trip geometry: the accepted polyline is returned to the client but not stored for audit.
