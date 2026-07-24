package auth

import (
	"testing"
	"time"
)

func TestGenerateAndValidateToken(t *testing.T) {
	m := NewManager("test-secret", time.Hour)

	token, expiresAt, err := m.GenerateToken("user-1", "driver")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token == "" {
		t.Fatal("expected non-empty token")
	}
	if !expiresAt.After(time.Now()) {
		t.Fatal("expected expiry in the future")
	}

	claims, err := m.ValidateToken(token)
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if claims.UserID != "user-1" || claims.Role != "driver" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestValidateToken_WrongSecret(t *testing.T) {
	m1 := NewManager("secret-a", time.Hour)
	m2 := NewManager("secret-b", time.Hour)

	token, _, err := m1.GenerateToken("user-1", "rider")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := m2.ValidateToken(token); err == nil {
		t.Fatal("expected validation to fail with wrong secret")
	}
}

func TestValidateToken_Expired(t *testing.T) {
	m := NewManager("test-secret", -time.Hour)

	token, _, err := m.GenerateToken("user-1", "driver")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := m.ValidateToken(token); err == nil {
		t.Fatal("expected validation to fail for expired token")
	}
}

func TestValidateToken_Malformed(t *testing.T) {
	m := NewManager("test-secret", time.Hour)

	if _, err := m.ValidateToken("not-a-jwt"); err == nil {
		t.Fatal("expected validation to fail for malformed token")
	}
}
