// Package eventstream subscribes the gateway to dispatch's Redis Pub/Sub
// channels and exposes them as byte streams. It is transport plumbing only; the
// handlers decide which channel a caller may read.
package eventstream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Broker is the gateway-side subscription seam. Tests can replace it with an
// in-memory implementation.
type Broker interface {
	Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error)
}

// RedisBroker subscribes to the shared Redis instance used by dispatch.
type RedisBroker struct {
	client *redis.Client
}

func NewRedisBroker(url string) (*RedisBroker, error) {
	options, err := redis.ParseURL(strings.TrimSpace(url))
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	client := redis.NewClient(options)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("connect realtime Redis: %w", err)
	}
	return &RedisBroker{client: client}, nil
}

func (b *RedisBroker) Close() error {
	if b == nil || b.client == nil {
		return nil
	}
	return b.client.Close()
}

func (b *RedisBroker) Subscribe(ctx context.Context, channel string) (<-chan []byte, func(), error) {
	if b == nil || b.client == nil {
		return nil, nil, errors.New("realtime broker is not configured")
	}
	channel = strings.TrimSpace(channel)
	if channel == "" {
		return nil, nil, errors.New("realtime channel is required")
	}
	pubsub := b.client.Subscribe(ctx, channel)
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, nil, fmt.Errorf("subscribe to %s: %w", channel, err)
	}

	messages := pubsub.Channel()
	events := make(chan []byte, 32)
	done := make(chan struct{})
	var once sync.Once
	stop := func() {
		once.Do(func() {
			close(done)
			_ = pubsub.Close()
		})
	}

	go func() {
		defer close(events)
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case message, ok := <-messages:
				if !ok {
					return
				}
				select {
				case events <- []byte(message.Payload):
				case <-ctx.Done():
					return
				case <-done:
					return
				}
			}
		}
	}()
	return events, stop, nil
}

var _ Broker = (*RedisBroker)(nil)
