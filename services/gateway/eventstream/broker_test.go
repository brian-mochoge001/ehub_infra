package eventstream

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestRedisBrokerForwardsPublishedMessages(t *testing.T) {
	server := miniredis.RunT(t)
	broker, err := NewRedisBroker("redis://" + server.Addr() + "/0")
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events, stop, err := broker.Subscribe(ctx, "test:channel")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()

	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	defer client.Close()
	if err := client.Publish(ctx, "test:channel", "hello").Err(); err != nil {
		t.Fatal(err)
	}

	select {
	case message := <-events:
		if string(message) != "hello" {
			t.Fatalf("message = %q, want hello", message)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for realtime message")
	}
}

func TestRedisBrokerRejectsEmptyChannel(t *testing.T) {
	server := miniredis.RunT(t)
	broker, err := NewRedisBroker("redis://" + server.Addr() + "/0")
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close()
	if _, _, err := broker.Subscribe(context.Background(), " "); err == nil {
		t.Fatal("Subscribe() error = nil, want empty-channel error")
	}
}

func TestRedisBrokerStopsOnContextCancel(t *testing.T) {
	server := miniredis.RunT(t)
	broker, err := NewRedisBroker("redis://" + server.Addr() + "/0")
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close()

	ctx, cancel := context.WithCancel(context.Background())
	events, stop, err := broker.Subscribe(ctx, "test:channel")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case _, ok := <-events:
		if ok {
			t.Fatal("events channel remained open after cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for events channel to close")
	}
	stop()
}
