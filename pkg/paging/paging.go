// Package paging binds short-lived, bidirectional keyset cursors to one query.
package paging

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Key struct {
	Rank int64  `json:"r,omitempty"`
	Name string `json:"n,omitempty"`
	ID   string `json:"i"`
}

func (a Key) Compare(b Key) int {
	return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
}

type cursor struct {
	Key     Key   `json:"k"`
	Before  bool  `json:"b,omitempty"`
	Expires int64 `json:"e"`
}
type Pager struct {
	signing []byte
	at      *cursor
	header  http.Header
}

var ErrCursor = errors.New("invalid or expired cursor for this query")

func New(w http.ResponseWriter, r *http.Request, secret, viewer string) (*Pager, error) {
	q := r.URL.Query()
	raw := q.Get("cursor")
	q.Del("cursor")
	q.Del("offset")
	hash := hmac.New(sha256.New, []byte(secret))
	_, _ = hash.Write([]byte("cask:page:v1\x00" + viewer + "\x00" + r.URL.Path + "\x00" + q.Encode()))
	p := &Pager{signing: hash.Sum(nil), header: w.Header()}
	if raw == "" {
		return p, nil
	}
	if len(raw) > 8192 || r.URL.Query().Has("offset") {
		return nil, ErrCursor
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(data) <= sha256.Size {
		return nil, ErrCursor
	}
	payload, signature := data[:len(data)-sha256.Size], data[len(data)-sha256.Size:]
	var c cursor
	if !hmac.Equal(signature, p.sign(payload)) || json.Unmarshal(payload, &c) != nil || c.Expires <= time.Now().Unix() {
		return nil, ErrCursor
	}
	p.at = &c
	return p, nil
}
func (p *Pager) sign(payload []byte) []byte {
	h := hmac.New(sha256.New, p.signing)
	_, _ = h.Write(payload)
	return h.Sum(nil)
}
func (p *Pager) encode(k Key, before bool) string {
	b, _ := json.Marshal(cursor{k, before, time.Now().Add(time.Hour).Unix()})
	return base64.RawURLEncoding.EncodeToString(append(b, p.sign(b)...))
}

// Window returns a half-open range over an ordered result. The boundary row
// need not still exist. Backward navigation keeps the original display order.
func (p *Pager) Window(n, offset, limit int, desc bool, key func(int) Key) (int, int) {
	start := min(n, offset)
	end := min(n, start+limit)
	if p == nil {
		return start, end
	}
	if p.at != nil {
		boundary := sort.Search(n, func(i int) bool {
			c := key(i).Compare(p.at.Key)
			if desc {
				c = -c
			}
			return c > 0 || c == 0 && p.at.Before
		})
		if p.at.Before {
			end = boundary
			start = max(0, end-limit)
		} else {
			start = boundary
			end = min(n, start+limit)
		}
	}
	if start < end {
		if start > 0 {
			p.header.Set("X-Cask-Prev", p.encode(key(start), true))
		}
		if end < n {
			p.header.Set("X-Cask-Next", p.encode(key(end-1), false))
		}
	} else if p.at != nil && n > 0 {
		if p.at.Before {
			p.header.Set("X-Cask-Next", p.encode(p.at.Key, false))
		} else {
			p.header.Set("X-Cask-Prev", p.encode(p.at.Key, true))
		}
	}
	return start, end
}

// Links constructs public links from gateway-owned paths only. Service
// addresses, credentials and client-supplied hosts never enter a Link header.
func Links(path string, query url.Values, h http.Header) string {
	q := url.Values{}
	for k, v := range query {
		if k != "offset" && k != "cursor" && len(v) > 0 && v[0] != "" {
			q.Set(k, v[0])
		}
	}
	var links []string
	for _, rel := range []string{"prev", "next"} {
		if token := h.Get("X-Cask-" + rel); token != "" {
			q.Set("cursor", token)
			links = append(links, "<"+path+"?"+q.Encode()+">; rel="+strconv.Quote(rel))
		}
	}
	return strings.Join(links, ", ")
}
