package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestVerifier(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, wrongKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "test-key", "kty": "OKP", "crv": "Ed25519", "alg": "EdDSA",
			"x": base64.RawURLEncoding.EncodeToString(public),
		}}})
	}))
	defer server.Close()
	v, err := NewVerifier("issuer", "cask-api", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	signed := func(t *testing.T, claims jwt.RegisteredClaims, key ed25519.PrivateKey, kid string) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
		token.Header["kid"] = kid
		s, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return "Bearer " + s
	}
	valid := jwt.RegisteredClaims{Issuer: "issuer", Subject: "user-123", Audience: jwt.ClaimStrings{"cask-api"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute))}
	p, err := v.Verify(context.Background(), signed(t, valid, private, "test-key"))
	if err != nil || p.Subject != "user-123" {
		t.Fatalf("valid token rejected: %v", err)
	}
	_, err = v.Verify(context.Background(), signed(t, valid, private, "test-key"))
	if err != nil || requests.Load() != 1 {
		t.Fatalf("valid cached key: requests=%d error=%v", requests.Load(), err)
	}

	expired := valid
	expired.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))
	wrongAudience := valid
	wrongAudience.Audience = jwt.ClaimStrings{"other-api"}
	wrongIssuer := valid
	wrongIssuer.Issuer = "other"
	missingSubject := valid
	missingSubject.Subject = ""
	missingExpiry := valid
	missingExpiry.ExpiresAt = nil
	for name, value := range map[string]string{
		"missing": "", "malformed": "Bearer nope",
		"expired":            signed(t, expired, private, "test-key"),
		"wrong issuer":       signed(t, wrongIssuer, private, "test-key"),
		"wrong audience":     signed(t, wrongAudience, private, "test-key"),
		"missing subject":    signed(t, missingSubject, private, "test-key"),
		"missing expiration": signed(t, missingExpiry, private, "test-key"),
		"wrong signature":    signed(t, valid, wrongKey, "test-key"),
		"unknown key":        signed(t, valid, private, "unknown"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := v.Verify(context.Background(), value); err == nil {
				t.Fatal("accepted invalid token")
			}
		})
	}
}
