package core

import (
	"testing"
)

func TestParseRecoveryRef(t *testing.T) {
	tests := []struct {
		input    string
		wantID   string
		wantIsObj bool
		wantErr  bool
	}{
		{"tsr_abc123", "abc123", false, false},
		{"tsr://myobject", "myobject", true, false},
		{"tsr:legacy", "legacy", false, false},
		{"<<tsr:embedded>>", "embedded", false, false},
		{"", "", false, true},
		{"invalid", "", false, true},
		{"tsr_nothex", "", false, true},
	}

	for _, tt := range tests {
		got, err := ParseRecoveryRef(tt.input)
		if tt.wantErr {
			if err == nil {
				t.Errorf("ParseRecoveryRef(%q) expected error, got nil", tt.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseRecoveryRef(%q) unexpected error: %v", tt.input, err)
			continue
		}
		if got.ID != tt.wantID {
			t.Errorf("ParseRecoveryRef(%q) ID = %q, want %q", tt.input, got.ID, tt.wantID)
		}
		if got.IsObj != tt.wantIsObj {
			t.Errorf("ParseRecoveryRef(%q) IsObj = %v, want %v", tt.input, got.IsObj, tt.wantIsObj)
		}
	}
}

func TestMakeByteHandle(t *testing.T) {
	data := []byte("test data")
	handle := MakeByteHandle(data)
	if len(handle) != 4+32 { // "tsr_" + 32 hex chars
		t.Errorf("handle length = %d, want 36", len(handle))
	}
	if handle[:4] != "tsr_" {
		t.Errorf("handle prefix = %q, want tsr_", handle[:4])
	}

	// Same data should produce same handle
	handle2 := MakeByteHandle(data)
	if handle != handle2 {
		t.Errorf("handles not equal: %q != %q", handle, handle2)
	}
}

func TestTokenCounter(t *testing.T) {
	data := []byte("Hello world")
	count, err := DefaultCounter.Count(data)
	if err != nil {
		t.Errorf("Count error: %v", err)
	}
	if count <= 0 {
		t.Errorf("count = %d, want > 0", count)
	}

	basis := DefaultCounter.Basis()
	if basis == "" {
		t.Errorf("basis is empty")
	}
}