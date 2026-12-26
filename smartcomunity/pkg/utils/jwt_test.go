package utils

import (
	"testing"

	"smartcommunity/internal/config"
)

func TestGenerateTokenProducesUniqueJWTs(t *testing.T) {
	oldConfig := config.Conf
	t.Cleanup(func() { config.Conf = oldConfig })
	config.Conf = &config.Config{JWTSecret: "unit-test-jwt-signing-secret"}

	seenTokens := make(map[string]struct{}, 5)
	seenIDs := make(map[string]struct{}, 5)
	for range 5 {
		token, err := GenerateToken(42, "user")
		if err != nil {
			t.Fatalf("GenerateToken failed: %v", err)
		}
		if _, dup := seenTokens[token]; dup {
			t.Fatalf("GenerateToken returned duplicate token within tight loop")
		}
		seenTokens[token] = struct{}{}

		claims, err := ParseToken(token)
		if err != nil {
			t.Fatalf("ParseToken failed: %v", err)
		}
		if claims.UserID != 42 || claims.Role != "user" {
			t.Fatalf("got claims (%d, %q), want (42, %q)", claims.UserID, claims.Role, "user")
		}
		if claims.ID == "" {
			t.Fatal("expected non-empty jti claim")
		}
		if _, dup := seenIDs[claims.ID]; dup {
			t.Fatalf("duplicate jti claim %q", claims.ID)
		}
		seenIDs[claims.ID] = struct{}{}
	}
}
