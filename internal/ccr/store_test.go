package ccr

import (
	"context"
	"testing"
)

func TestStoreBasic(t *testing.T) {
	ctx := context.Background()

	store, err := InMemoryStore()
	if err != nil {
		t.Fatalf("InMemoryStore: %v", err)
	}
	defer store.Close()

	// Store some data
	data := []byte("test payload for recovery")
	handle, err := store.Store(ctx, data)
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	// Retrieve it
	retrieved, err := store.Retrieve(ctx, handle)
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}

	if string(retrieved) != string(data) {
		t.Errorf("retrieved != original: %q != %q", retrieved, data)
	}

	// Verify
	byteLen, sha256Hex, err := store.Verify(ctx, handle)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if byteLen != len(data) {
		t.Errorf("byteLen = %d, want %d", byteLen, len(data))
	}
	if sha256Hex == "" {
		t.Errorf("sha256Hex is empty")
	}
}

func TestStoreUnknownHandle(t *testing.T) {
	ctx := context.Background()

	store, err := InMemoryStore()
	if err != nil {
		t.Fatalf("InMemoryStore: %v", err)
	}
	defer store.Close()

	_, err = store.Retrieve(ctx, "tsr_unknown")
	if err == nil {
		t.Errorf("expected error for unknown handle")
	}
}

func TestStoreCapacity(t *testing.T) {
	ctx := context.Background()

	store, err := NewStore(StoreConfig{
		InMemory: true,
		MaxBytes: 100, // Very small limit
	})
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	defer store.Close()

	// Store data that exceeds capacity
	data := make([]byte, 200)
	for i := range data {
		data[i] = byte(i)
	}

	_, err = store.Store(ctx, data)
	if err == nil {
		t.Errorf("expected capacity error")
	}
}

func TestStoreStats(t *testing.T) {
	ctx := context.Background()

	store, err := InMemoryStore()
	if err != nil {
		t.Fatalf("InMemoryStore: %v", err)
	}
	defer store.Close()

	// Store some data
	data := []byte("test payload")
	_, err = store.Store(ctx, data)
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	ret, bytes, integrity, err := store.Stats()
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}
	if ret != 1 {
		t.Errorf("retained = %d, want 1", ret)
	}
	if bytes != int64(len(data)) {
		t.Errorf("bytes = %d, want %d", bytes, len(data))
	}
	if integrity != "ok" {
		t.Errorf("integrity = %q, want ok", integrity)
	}
}