package auth

import (
	"testing"
	"time"
)

func TestSignParseRoundTrip(t *testing.T) {
	o := Options{Secret: "qingju-user-secret-change-me", Expire: time.Hour, Issuer: "qingju-bike"}
	c := NewClaims(1, "nick", o.Issuer, o.Expire)
	tk, err := Sign(o, c)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	parsed, err := Parse(o, tk)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.UserID != 1 {
		t.Fatalf("uid = %d, want 1", parsed.UserID)
	}
}
