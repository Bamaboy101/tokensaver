package engine

import (
	"context"
	"testing"

	"github.com/tokensaver/tokensaver/internal/core"
)

func TestEngineBasic(t *testing.T) {
	eng, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	ctx := context.Background()

	// Test with simple JSON
	data := []byte(`{"key": "value", "numbers": [1,2,3,4,5]}`)
	result, err := eng.Compress(ctx, data, core.Options{})
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}

	if result.TokensBefore <= 0 {
		t.Errorf("TokensBefore = %d, want > 0", result.TokensBefore)
	}
	if result.TokensAfter <= 0 {
		t.Errorf("TokensAfter = %d, want > 0", result.TokensAfter)
	}
	if result.Basis != "inferred" {
		t.Errorf("Basis = %q, want inferred", result.Basis)
	}
}

func TestEngineLossyCompression(t *testing.T) {
	eng, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	ctx := context.Background()

	// Large JSON that should trigger json_skeleton (lossy)
	data := []byte(`{"users": [{"id": 1, "name": "Alice", "email": "alice@example.com"}, {"id": 2, "name": "Bob", "email": "bob@example.com"}, {"id": 3, "name": "Charlie", "email": "charlie@example.com"}, {"id": 4, "name": "Diana", "email": "diana@example.com"}, {"id": 5, "name": "Eve", "email": "eve@example.com"}]}`)
	result, err := eng.Compress(ctx, data, core.Options{})
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}

	// Should have used a lossy method
	if result.Method == "none" {
		t.Errorf("expected lossy method, got none")
	}

	// Should have recovery handle
	if result.RecoveryHandle == "" {
		t.Errorf("expected recovery handle for lossy compression")
	}
	if result.RecoveryRequired != true {
		t.Errorf("RecoveryRequired = %v, want true", result.RecoveryRequired)
	}
}

func TestEngineRetrieve(t *testing.T) {
	eng, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	ctx := context.Background()

	// Large JSON that should trigger lossy compression
	data := []byte(`{"users": [{"id": 1, "name": "Alice", "email": "alice@example.com"}, {"id": 2, "name": "Bob", "email": "bob@example.com"}, {"id": 3, "name": "Charlie", "email": "charlie@example.com"}, {"id": 4, "name": "Diana", "email": "diana@example.com"}, {"id": 5, "name": "Eve", "email": "eve@example.com"}]}`)
	result, err := eng.Compress(ctx, data, core.Options{})
	if err != nil {
		t.Fatalf("Compress: %v", err)
	}

	if result.RecoveryHandle == "" {
		t.Fatal("no recovery handle")
	}

	// Retrieve the original
	retrieved, byteLen, _, narrowed, err := eng.Retrieve(ctx, result.RecoveryHandle, "", false)
	if err != nil {
		t.Fatalf("Retrieve: %v", err)
	}

	if string(retrieved) != string(data) {
		t.Errorf("retrieved != original: %q != %q", retrieved, data)
	}
	if byteLen != len(data) {
		t.Errorf("byteLen = %d, want %d", byteLen, len(data))
	}
	if narrowed {
		t.Errorf("narrowed = true, want false (no query)")
	}
}

func TestEngineDetect(t *testing.T) {
	eng, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	ctx := context.Background()

	tests := []struct {
		input    []byte
		wantType core.ContentType
	}{
		{[]byte(`{"key": "value"}`), core.ContentTypeJSON},
		{[]byte("PASS\nFAIL\nok"), core.ContentTypeTestReport},
		{[]byte("@@ -1,3 +1,4 @@\n line\n+added"), core.ContentTypeDiff},
		{[]byte("<html><body>test</body></html>"), core.ContentTypeHTML},
	}

	for _, tt := range tests {
		result := eng.Detect(ctx, tt.input)
		if result.Type != tt.wantType {
			t.Errorf("Detect(%q) = %v, want %v", tt.input, result.Type, tt.wantType)
		}
	}
}

func TestEngineStats(t *testing.T) {
	eng, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer eng.Close()

	ctx := context.Background()

	stats, err := eng.Stats(ctx, core.StatsScopeSession)
	if err != nil {
		t.Fatalf("Stats: %v", err)
	}

	if stats.Requests != 0 {
		t.Errorf("Requests = %d, want 0", stats.Requests)
	}
	if stats.Basis != "inferred" {
		t.Errorf("Basis = %q, want inferred", stats.Basis)
	}
}