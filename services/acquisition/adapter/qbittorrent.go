package adapter

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var qbKey = regexp.MustCompile(`^qbt_[A-Za-z0-9]{28}$`)

type sessionKey struct {
	id          string
	revision    int
	fingerprint [32]byte
}
type session struct {
	cookie  string
	expires time.Time
}

func key(c Connection) sessionKey {
	return sessionKey{c.ID, c.Revision, sha256.Sum256([]byte(c.URL + "\x00" + c.Username + "\x00" + c.Secret))}
}

type qbitAdapter struct {
	baseAdapter
	mu       sync.Mutex
	sessions map[sessionKey]session
}

func (s *qbitAdapter) Validate(c Connection) error {
	if c.Username == "" && !qbKey.MatchString(c.Secret) {
		return errors.New("Supply a qBittorrent API key or username and password")
	}
	return nil
}
func qbHeaders(req *http.Request, c Connection) {
	origin := req.URL.Scheme + "://" + req.URL.Host
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	req.Header.Set("Accept", "application/json")
	if c.Username == "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}
}
func (s *qbitAdapter) qbSession(ctx context.Context, c Connection, refresh bool) (string, error) {
	s.mu.Lock()
	k := key(c)
	cached := s.sessions[k]
	s.mu.Unlock()
	if !refresh && time.Now().Before(cached.expires) && cached.cookie != "" {
		return cached.cookie, nil
	}
	form := url.Values{"username": {c.Username}, "password": {c.Secret}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c, "api", "v2", "auth", "login").String(), strings.NewReader(form))
	if err != nil {
		return "", errUpstream
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	qbHeaders(req, c)
	body, res, err := s.read(req)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(body)) != "Ok." {
		return "", errCredentials
	}
	for _, cookie := range res.Cookies() {
		if cookie.Name == "SID" && cookie.Value != "" && len(cookie.Value) < 4096 {
			s.mu.Lock()
			// Snapshot fingerprint prevents reusing a session after credential edits.
			for k, v := range s.sessions {
				if time.Now().After(v.expires) {
					delete(s.sessions, k)
				}
			}
			if len(s.sessions) >= 32 {
				clear(s.sessions)
			}
			s.sessions[k] = session{cookie.Value, time.Now().Add(5 * time.Minute)}
			s.mu.Unlock()
			return cookie.Value, nil
		}
	}
	return "", errCredentials
}

type qbRecord struct {
	Hash     string   `json:"hash"`
	Name     string   `json:"name"`
	State    string   `json:"state"`
	Progress *float64 `json:"progress"`
	Size     *int64   `json:"size"`
	Rate     *int64   `json:"dlspeed"`
	ETA      *int64   `json:"eta"`
}

func qbState(raw string) string {
	switch strings.ToLower(raw) {
	case "error", "missingfiles":
		return "failed"
	case "pauseddl", "pausedup", "stoppeddl", "stoppedup":
		return "paused"
	case "checkingup", "checkingdl", "checkingresumedata", "allocating", "moving":
		return "checking"
	case "queuedup", "queueddl", "stalleddl", "metadl", "forcedmetadl":
		return "queued"
	case "downloading", "forceddl":
		return "downloading"
	case "uploading", "stalledup", "forcedup":
		return "seeding"
	default:
		return "unknown"
	}
}
func (s *qbitAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	var cookie string
	var err error
	if c.Username != "" {
		cookie, err = s.qbSession(ctx, c, false)
		if err != nil {
			return nil, false, err
		}
	}
	fetch := func() ([]byte, error) {
		u := endpoint(c, "api", "v2", "torrents", "info")
		u.RawQuery = url.Values{"filter": {"all"}, "limit": {strconv.Itoa(maxTransfers + 1)}, "sort": {"added_on"}, "reverse": {"true"}}.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, errUpstream
		}
		qbHeaders(req, c)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "SID", Value: cookie})
		}
		b, _, err := s.read(req)
		return b, err
	}
	b, err := fetch()
	if err == errCredentials && c.Username != "" {
		cookie, err = s.qbSession(ctx, c, true)
		if err != nil {
			return nil, false, err
		}
		b, err = fetch()
	}
	if err != nil {
		return nil, false, err
	}
	var records []qbRecord
	if json.Unmarshal(b, &records) != nil || records == nil {
		return nil, false, errUpstream
	}
	items := []Transfer{}
	seen := map[string]bool{}
	for _, r := range records {
		if r.Hash == "" || r.Name == "" || seen[r.Hash] {
			continue
		}
		seen[r.Hash] = true
		items = append(items, observed("torrent", r.Hash, r.Name, qbState(r.State), r.Progress, r.Size, r.Rate, r.ETA))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}
