package api

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const webBodyLimit = 64 << 10

// Web forms and authentication are small. Bulk operations use the separately
// registered API routes, with their own limits. Read the entire bounded form
// before proxying so an incomplete body cannot initiate an upstream write.
func webForms(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > webBodyLimit {
			http.Error(w, "Form too large", http.StatusRequestEntityTooLarge)
			return
		}
		if enc := r.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
			http.Error(w, "Unsupported form encoding", http.StatusUnsupportedMediaType)
			return
		}
		if r.Body != nil && r.Body != http.NoBody {
			rc := http.NewResponseController(w)
			_ = rc.SetReadDeadline(time.Now().Add(10 * time.Second))
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, webBodyLimit))
			_ = rc.SetReadDeadline(time.Time{})
			if err != nil {
				var limit *http.MaxBytesError
				var timeout net.Error
				switch {
				case errors.As(err, &limit):
					http.Error(w, "Form too large", http.StatusRequestEntityTooLarge)
				case errors.As(err, &timeout) && timeout.Timeout():
					http.Error(w, "Form timed out", http.StatusRequestTimeout)
				default:
					http.Error(w, "Invalid form", http.StatusBadRequest)
				}
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(data))
			r.ContentLength = int64(len(data))
			r.TransferEncoding = nil
			r.Trailer = nil
		}
		next.ServeHTTP(w, r)
	})
}

type proxyNetworks []netip.Prefix

func parseProxyNetworks(value string) (proxyNetworks, error) {
	var networks proxyNetworks
	if value == "" {
		return nil, nil
	}
	for _, item := range strings.Split(value, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() || prefix != prefix.Masked() {
			return nil, errors.New("CASK_TRUSTED_PROXIES requires a comma-separated list of specific network prefixes")
		}
		networks = append(networks, prefix)
	}
	return networks, nil
}

func (nets proxyNetworks) trusted(ip netip.Addr) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// Only honor hops asserted by an explicitly trusted peer. Send one verified
// address to Better Auth, never an arbitrary chain supplied by the browser.
func (nets proxyNetworks) client(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	addr := peer.Unmap()
	if !nets.trusted(addr) {
		return addr.String()
	}
	chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(chain) - 1; i >= 0 && nets.trusted(addr); i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(chain[i]))
		if err != nil || ip.Zone() != "" {
			return peer.Unmap().String()
		}
		addr = ip.Unmap()
	}
	return addr.String()
}
