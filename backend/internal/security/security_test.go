package security

import (
	"testing"
	"time"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/google/uuid"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := HashPassword("StrongPass123")
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	ok, err := VerifyPassword("StrongPass123", hash)
	if err != nil || !ok {
		t.Fatalf("expected password verification to succeed, ok=%v err=%v", ok, err)
	}

	ok, err = VerifyPassword("WrongPass123", hash)
	if err != nil {
		t.Fatalf("unexpected verify error: %v", err)
	}
	if ok {
		t.Fatal("expected wrong password to fail verification")
	}
}

func TestTokenManager(t *testing.T) {
	mgr := NewTokenManager(
		"super-secret-key-at-least-32-chars!!",
		"test-issuer",
		"test-audience",
		15*time.Minute,
		24*time.Hour,
	)

	user := domain.User{
		ID:    uuid.New(),
		Email: "user@example.com",
		Role:  domain.RoleUser,
	}

	tokenStr, err := mgr.IssueAccessToken(user)
	if err != nil {
		t.Fatalf("issue access token: %v", err)
	}

	claims, err := mgr.ParseAccessToken(tokenStr)
	if err != nil {
		t.Fatalf("parse access token: %v", err)
	}
	if claims.Subject != user.ID.String() || claims.Email != user.Email || claims.Role != user.Role {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	otherMgr := NewTokenManager("different-secret-key-at-least-32-chars", "test-issuer", "test-audience", 15*time.Minute, 24*time.Hour)
	if _, err := otherMgr.ParseAccessToken(tokenStr); err == nil {
		t.Fatal("expected token signed with different secret to fail")
	}

	raw1, hash1, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("generate refresh token: %v", err)
	}
	raw2, hash2, err := GenerateRefreshToken()
	if err != nil {
		t.Fatalf("generate refresh token 2: %v", err)
	}
	if raw1 == raw2 || hash1 == hash2 || hash1 != HashToken(raw1) {
		t.Fatal("refresh token generation or hashing invariant violated")
	}
}
