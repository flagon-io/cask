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

var qbSID = regexp.MustCompile(`^(?:SID|QBT_SID_[0-9]{1,5})$`)
var qbKey = regexp.MustCompile(`^qbt_[A-Za-z0-9]{28}$`)

type sessionKey struct {
	id          string
	revision    int
	fingerprint [32]byte
}
type session struct {
	cookie  *http.Cookie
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
func (s *qbitAdapter) qbSession(ctx context.Context, c Connection, refresh bool) (*http.Cookie, error) {
	s.mu.Lock()
	k := key(c)
	cached := s.sessions[k]
	s.mu.Unlock()
	if !refresh && time.Now().Before(cached.expires) && cached.cookie != nil {
		return cached.cookie, nil
	}
	form := url.Values{"username": {c.Username}, "password": {c.Secret}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c, "api", "v2", "auth", "login").String(), strings.NewReader(form))
	if err != nil {
		return nil, errUpstream
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	qbHeaders(req, c)
	body, res, err := s.readStatus(req, http.StatusOK, http.StatusNoContent)
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusOK && strings.TrimSpace(string(body)) != "Ok." {
		return nil, errCredentials
	}
	for _, cookie := range res.Cookies() {
		if qbSID.MatchString(cookie.Name) && cookie.Value != "" && len(cookie.Value) < 4096 {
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
			s.sessions[k] = session{cookie, time.Now().Add(5 * time.Minute)}
			s.mu.Unlock()
			return cookie, nil
		}
	}
	return nil, errCredentials
}

type qbRecord struct {
	Upload     *int64   `json:"upspeed"`
	Uploaded   *int64   `json:"uploaded"`
	Ratio      *float64 `json:"ratio"`
	SavePath   string   `json:"save_path"`
	AmountLeft *int64   `json:"amount_left"`
	Hash       string   `json:"hash"`
	Name       string   `json:"name"`
	Category   string   `json:"category"`
	Tags       string   `json:"tags"`
	State      string   `json:"state"`
	Progress   *float64 `json:"progress"`
	Size       *int64   `json:"size"`
	Rate       *int64   `json:"dlspeed"`
	ETA        *int64   `json:"eta"`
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
func (s *qbitAdapter) authorize(ctx context.Context, req *http.Request, c Connection, refresh bool) error {
	qbHeaders(req, c)
	if c.Username != "" {
		cookie, err := s.qbSession(ctx, c, refresh)
		if err != nil {
			return err
		}
		req.AddCookie(cookie)
	}
	return nil
}

// Retry only a failed read with an expired WebUI session. A write is never replayed.
func (s *qbitAdapter) get(ctx context.Context, c Connection, action string, query url.Values) ([]byte, error) {
	u := endpoint(c, "api", "v2", "torrents", action)
	u.RawQuery = query.Encode()
	for _, refresh := range []bool{false, true} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, errUpstream
		}
		if err = s.authorize(ctx, req, c, refresh); err != nil {
			return nil, err
		}
		b, _, err := s.read(req)
		if err != errCredentials || refresh || c.Username == "" {
			return b, err
		}
	}
	return nil, errCredentials
}
func (s *qbitAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	b, err := s.get(ctx, c, "info", url.Values{"filter": {"all"}, "limit": {strconv.Itoa(maxTransfers + 1)}, "sort": {"added_on"}, "reverse": {"true"}})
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
		item := observedTorrent(r.Hash, r.Name, qbState(r.State), r.Progress, r.Size, r.Rate, r.ETA, r.Upload, r.Uploaded, r.Ratio)
		item.Label, item.Category = r.Tags, r.Category
		items = append(items, item)
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}
