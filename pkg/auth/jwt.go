package auth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	cacheTTL        = 5 * time.Minute
	refreshInterval = 5 * time.Second
	maxJWKSBytes    = 128 << 10
	maxTokenBytes   = 8 << 10
)

// Verifier validates Better Auth's Ed25519-signed JWTs against a fixed,
// operator-configured JWKS endpoint. It never trusts a URL from a token.
type Verifier struct {
	issuer      string
	audience    string
	jwksURL     string
	client      *http.Client
	mu          sync.Mutex
	keys        map[string]ed25519.PublicKey
	refreshed   time.Time
	lastAttempt time.Time
}

// Principal contains the authenticated identity, not authorization decisions.
type Principal struct {
	Subject string
	Role    string
}

func NewVerifier(issuer, audience, jwksURL string) (*Verifier, error) {
	u, err := url.Parse(jwksURL)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("JWKS URL must be an absolute HTTP(S) URL")
	}
	if issuer == "" || audience == "" {
		return nil, errors.New("JWT issuer and audience are required")
	}
	return &Verifier{
		issuer: issuer, audience: audience, jwksURL: u.String(),
		client: &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("JWKS redirects are not permitted")
			},
		},
	}, nil
}

func (v *Verifier) Verify(ctx context.Context, authorization string) (Principal, error) {
	parts := strings.Fields(authorization)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || len(parts[1]) > maxTokenBytes {
		return Principal{}, errors.New("invalid bearer authorization")
	}
	claims := &struct {
		jwt.RegisteredClaims
		Role string `json:"caskRole"`
	}{}
	token, err := jwt.ParseWithClaims(parts[1], claims, func(token *jwt.Token) (any, error) {
		kid, ok := token.Header["kid"].(string)
		if !ok || kid == "" || len(kid) > 256 {
			return nil, errors.New("missing or invalid JWT key identifier")
		}
		return v.key(ctx, kid)
	}, jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(v.issuer), jwt.WithAudience(v.audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(15*time.Second))
	if err != nil || !token.Valid || claims.Subject == "" {
		return Principal{}, errors.New("invalid or expired bearer token")
	}
	return Principal{Subject: claims.Subject, Role: claims.Role}, nil
}

type jwk struct {
	KID string `json:"kid"`
	KTY string `json:"kty"`
	CRV string `json:"crv"`
	ALG string `json:"alg"`
	Use string `json:"use"`
	X   string `json:"x"`
}

func (v *Verifier) key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := time.Now()
	if key, exists := v.keys[kid]; exists && now.Sub(v.refreshed) < cacheTTL {
		return key, nil
	}
	if now.Sub(v.lastAttempt) < refreshInterval {
		return nil, errors.New("JWT key unavailable")
	}
	v.lastAttempt = now
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return nil, err
	}
	response, err := v.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("JWKS returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxJWKSBytes+1))
	if err != nil || len(body) > maxJWKSBytes {
		return nil, errors.New("invalid JWKS response size")
	}
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.Unmarshal(body, &set); err != nil {
		return nil, err
	}
	keys := make(map[string]ed25519.PublicKey)
	for _, key := range set.Keys {
		if key.KID == "" || key.KTY != "OKP" || key.CRV != "Ed25519" ||
			(key.ALG != "" && key.ALG != "EdDSA") || (key.Use != "" && key.Use != "sig") {
			continue
		}
		raw, err := base64.RawURLEncoding.DecodeString(key.X)
		if err != nil || len(raw) != ed25519.PublicKeySize {
			continue
		}
		if _, exists := keys[key.KID]; exists {
			return nil, errors.New("duplicate JWKS key identifier")
		}
		keys[key.KID] = ed25519.PublicKey(raw)
	}
	if len(keys) == 0 {
		return nil, errors.New("no supported JWKS signing keys")
	}
	v.keys = keys
	v.refreshed = time.Now()
	if key, ok := keys[kid]; ok {
		return key, nil
	}
	return nil, errors.New("unknown JWT signing key")
}
