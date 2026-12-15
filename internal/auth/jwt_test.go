package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestPersistentBrowserSession(t *testing.T) {
	const key = "test-signing-key"
	raw, err := GenerateToken("owner", key)
	if err != nil {
		t.Fatal(err)
	}
	token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) {
		return []byte(key), nil
	}, jwt.WithTimeFunc(func() time.Time { return time.Now().AddDate(1, 0, 0) }))
	if err != nil {
		t.Fatal(err)
	}
	if expiry, err := token.Claims.GetExpirationTime(); err != nil || expiry != nil {
		t.Fatalf("unexpected expiry %v: %v", expiry, err)
	}
	if _, err := ValidateToken(raw, "another-key"); err == nil {
		t.Fatal("accepted a token signed with a different key")
	}
	old, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "owner", "exp": time.Now().Add(-time.Hour).Unix(),
	}).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateToken(old, key); err == nil {
		t.Fatal("expired legacy session became valid again")
	}
}

func TestGenerateValidateToken(t *testing.T) {
	token, err := GenerateToken("bob", "secret-key")
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}

	sub, err := ValidateToken(token, "secret-key")
	if err != nil {
		t.Fatalf("ValidateToken: %v", err)
	}
	if sub != "bob" {
		t.Errorf("sub = %q, want bob", sub)
	}
}

func TestValidateTokenWrongSecret(t *testing.T) {
	token, _ := GenerateToken("bob", "secret-key")
	if _, err := ValidateToken(token, "other-secret"); err == nil {
		t.Error("ожидалась ошибка для неверного секрета")
	}
}

func TestValidateTokenGarbage(t *testing.T) {
	if _, err := ValidateToken("not-a-token", "secret"); err == nil {
		t.Error("ожидалась ошибка для мусора")
	}
}
