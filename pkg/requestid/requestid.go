// Package requestid provides generated request correlation for internal HTTP.
package requestid

import (
	"context"
	"github.com/flagon-io/cask/pkg/ident"
	"net/http"
)

type key struct{}

func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := ident.NewV7()
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), key{}, id)))
	})
}
func Propagate(r *http.Request) {
	if id, ok := r.Context().Value(key{}).(string); ok {
		r.Header.Set("Request-Id", id)
	}
}
