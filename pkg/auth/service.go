package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
)

func NewServiceToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func validServiceToken(token string) bool {
	return len(token) >= 32 && len(token) <= 256 && !strings.ContainsAny(token, " \r\n\t")
}

// LoadServiceToken uses a configured environment secret or a shared secret file.
// Only the catalog process creates the file; API processes only read it.
func LoadServiceToken(create bool) (string, error) {
	if token := os.Getenv("CASK_INTERNAL_TOKEN"); token != "" {
		if !validServiceToken(token) {
			return "", errors.New("CASK_INTERNAL_TOKEN must be at least 32 characters, without whitespace")
		}
		return token, nil
	}
	path := os.Getenv("CASK_INTERNAL_TOKEN_FILE")
	if path == "" {
		return "", errors.New("CASK_INTERNAL_TOKEN or CASK_INTERNAL_TOKEN_FILE is required")
	}
	if create {
		token, err := NewServiceToken()
		if err != nil {
			return "", err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			_, writeErr := f.WriteString(token)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(path)
				return "", errors.New("could not initialize service token")
			}
			return token, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", errors.New("could not initialize service token")
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("could not read service token")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 257))
	token := strings.TrimSpace(string(b))
	if err != nil || len(b) > 256 || !validServiceToken(token) {
		return "", errors.New("invalid service token file")
	}
	return token, nil
}

func RequireService(secret string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := r.Header.Get("Authorization")
		if !validServiceToken(secret) || subtle.ConstantTimeCompare([]byte(provided), []byte("Bearer "+secret)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
