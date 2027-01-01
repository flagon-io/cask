package acquisition

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestPreviewRequiresConfirmedCreation(t *testing.T) {
	t.Setenv("CASK_CLIENTS_READ_ONLY", "false")
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := ident.NewV7()
	_, err = s.Put(id, contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{
		Name: "Engine", Kind: adapter.Engine, URL: "http://fixture", Secret: strings.Repeat("a", 64), Enabled: true, AllowSubmissions: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := s.state.Connections[0]
	hash := strings.Repeat("f", 40)
	opaque := adapter.OpaqueID(id, hash)
	token := strings.Repeat("b", 64)
	mux := http.NewServeMux()
	s.registerPreview(mux, token)
	check := func(secret, subject string, status int) {
		t.Helper()
		for _, suffix := range []string{"", "/stream"} {
			req := httptest.NewRequest("GET", "/v1/playback/transfers/"+opaque+suffix, nil)
			req.Header.Set("Authorization", "Bearer "+secret)
			req.Header.Set("X-Cask-Subject", subject)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != status {
				t.Fatalf("%q got %d expected %d", suffix, w.Code, status)
			}
		}
	}
	check("", "viewer", 401)
	check(token, "", 403)
	check(token, "viewer", 404)
	s.receipts = []dispatchReceipt{{Binding: c.binding(), ReviewHash: hash}}
	check(token, "viewer", 404)
	s.receipts[0].Hash = hash
	if engine, _, got := s.preview(opaque); engine == nil || got != hash {
		t.Fatal("confirmed preview missing")
	}
	s.clientsReadOnly = true
	check(token, "viewer", 404)
	s.clientsReadOnly = false
	s.state.Connections[0].AllowSubmissions = false
	check(token, "viewer", 404)
	s.state.Connections[0].AllowSubmissions = true
	s.state.Connections[0].BindingRevision = c.bindingRevision() + 1
	check(token, "viewer", 404)
}
