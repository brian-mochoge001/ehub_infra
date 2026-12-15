package storage

import (
	"bytes"
	"testing"
)

func TestLocalStoreRoundTrip(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	content := []byte("private identity evidence")
	key, err := store.Save(content)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := store.Read(key)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("read %q, want %q", got, content)
	}
	if err := store.Delete(key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Read(key); err == nil {
		t.Fatal("expected deleted evidence to be unreadable")
	}
}

func TestLocalStoreRejectsTraversalKeys(t *testing.T) {
	store, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	for _, key := range []string{"", "../secret", `..\secret`, "sub/dir"} {
		if _, err := store.Read(key); err == nil {
			t.Fatalf("expected key %q to be rejected", key)
		}
	}
}
