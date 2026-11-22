package util

import "testing"

func TestGenerateTokenLength(t *testing.T) {
	tok := GenerateToken(32)
	if len(tok) == 0 {
		t.Fatalf("expected non-empty token")
	}
	if tok2 := GenerateToken(32); tok2 == tok {
		t.Fatalf("expected two generated tokens to differ")
	}
}

func TestGenerateHexIDIsHex(t *testing.T) {
	id := GenerateHexID(8)
	if len(id) != 16 {
		t.Fatalf("expected 16 hex chars for 8 bytes, got %d (%s)", len(id), id)
	}
	for _, c := range id {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Fatalf("expected lowercase hex chars only, got %q in %s", c, id)
		}
	}
}

func TestGenerateConnectIDUnique(t *testing.T) {
	a := GenerateConnectID()
	b := GenerateConnectID()
	if a == b {
		t.Fatalf("expected two generated connect IDs to differ")
	}
}

func TestGenerateConnectKeyUnique(t *testing.T) {
	a := GenerateConnectKey()
	b := GenerateConnectKey()
	if a == b {
		t.Fatalf("expected two generated connect keys to differ")
	}
}
