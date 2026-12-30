package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestHashPasswordUsesSlowKDFAndFitsColumn(t *testing.T) {
	salt := "0123456789abcdef0123456789abcdef"
	h := HashPassword("correct-horse", salt)
	if len(h) != 64 {
		t.Fatalf("hash len = %d, want 64 (varchar(64))", len(h))
	}
	legacy := sha256.Sum256([]byte(salt + ":correct-horse"))
	if h == hex.EncodeToString(legacy[:]) {
		t.Fatal("hash must not be plain SHA-256")
	}
	if !VerifyPassword("correct-horse", salt, h) {
		t.Fatal("VerifyPassword should accept matching PBKDF2 hash")
	}
	if VerifyPassword("wrong-horse", salt, h) {
		t.Fatal("VerifyPassword should reject wrong password")
	}
}

func TestVerifyPasswordSupportsLegacyHash(t *testing.T) {
	salt := "shortsalt"
	legacy := sha256.Sum256([]byte(salt + ":legacy-pass"))
	hash := hex.EncodeToString(legacy[:])
	if !VerifyPassword("legacy-pass", salt, hash) {
		t.Fatal("VerifyPassword should accept legacy SHA-256 hash")
	}
	if VerifyPassword("wrong", salt, hash) {
		t.Fatal("VerifyPassword should reject wrong legacy password")
	}
}
