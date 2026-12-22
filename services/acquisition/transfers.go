package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

const maxTransfers = 100

func (s *Service) transfers(ctx context.Context, c savedConnection) ([]contract.AcquisitionTransfer, bool, error) {
	switch c.Kind {
	case "qbittorrent":
		return s.qbTransfers(ctx, c)
	case "transmission":
		return s.transmissionTransfers(ctx, c)
	case "sabnzbd":
		return s.sabTransfers(ctx, c)
	}
	return nil, false, errUpstream
}
func notNegative(n *int64) *int64 {
	if n == nil || *n < 0 {
		return nil
	}
	return n
}
func progress(n *float64) *float64 {
	if n == nil || math.IsNaN(*n) || math.IsInf(*n, 0) || *n < 0 || *n > 1 {
		return nil
	}
	return n
}
func eta(n *int64) *int64 {
	if n == nil || *n < 0 || *n >= 8640000 {
		return nil
	}
	return n
}
func observed(c savedConnection, id, title, status string, p *float64, size, rate, seconds *int64) contract.AcquisitionTransfer {
	return contract.AcquisitionTransfer{ID: opaqueID(c.ID, id), ConnectionID: c.ID, SourceName: c.Name, Protocol: protocol(c), Title: cleanTitle(c, title), Status: status, Progress: progress(p), SizeBytes: notNegative(size), DownloadBytesPerSecond: notNegative(rate), ETASeconds: eta(seconds)}
}

func qbHeaders(req *http.Request, c savedConnection) {
	origin := req.URL.Scheme + "://" + req.URL.Host
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", origin+"/")
	req.Header.Set("Accept", "application/json")
	if c.Username == "" {
		req.Header.Set("Authorization", "Bearer "+c.Secret)
	}
}
func (s *Service) qbSession(ctx context.Context, c savedConnection, refresh bool) (string, error) {
	s.mu.Lock()
	cached := s.sessions[c.ID]
	s.mu.Unlock()
	if !refresh && cached.revision == c.Revision && cached.cookie != "" {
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
			// A configuration edit while logging in invalidates the session.
			for _, current := range s.state.Connections {
				if current.ID == c.ID && current.Revision == c.Revision {
					s.sessions[c.ID] = session{c.Revision, cookie.Value}
					break
				}
			}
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
func (s *Service) qbTransfers(ctx context.Context, c savedConnection) ([]contract.AcquisitionTransfer, bool, error) {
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
	items := []contract.AcquisitionTransfer{}
	seen := map[string]bool{}
	for _, r := range records {
		if r.Hash == "" || r.Name == "" || seen[r.Hash] {
			continue
		}
		seen[r.Hash] = true
		items = append(items, observed(c, r.Hash, r.Name, qbState(r.State), r.Progress, r.Size, r.Rate, r.ETA))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}

type transmissionRecord struct {
	Hash           string   `json:"hashString"`
	ModernHash     string   `json:"hash_string"`
	Name           string   `json:"name"`
	Status         *int     `json:"status"`
	Error          int      `json:"error"`
	Progress       *float64 `json:"percentDone"`
	ModernProgress *float64 `json:"percent_done"`
	Size           *int64   `json:"totalSize"`
	ModernSize     *int64   `json:"total_size"`
	Rate           *int64   `json:"rateDownload"`
	ModernRate     *int64   `json:"rate_download"`
	ETA            *int64   `json:"eta"`
}

func transmissionState(code *int, err int) string {
	if err != 0 {
		return "failed"
	}
	if code == nil {
		return "unknown"
	}
	switch *code {
	case 0:
		return "paused"
	case 1, 2:
		return "checking"
	case 3, 5:
		return "queued"
	case 4:
		return "downloading"
	case 6:
		return "seeding"
	}
	return "unknown"
}
func (s *Service) transmissionTransfers(ctx context.Context, c savedConnection) ([]contract.AcquisitionTransfer, bool, error) {
	// 4.1+ JSON-RPC 2.0 and earlier 4.x RPC are both read-only. Fallback
	// only on an explicit RPC-level rejection; never replay mutations.
	var sid string
	call := func(modern bool) ([]byte, error) {
		var payload any
		if modern {
			payload = map[string]any{"jsonrpc": "2.0", "id": 1, "method": "torrent_get", "params": map[string]any{"fields": []string{"hash_string", "name", "status", "error", "percent_done", "total_size", "rate_download", "eta"}}}
		} else {
			payload = map[string]any{"method": "torrent-get", "arguments": map[string]any{"fields": []string{"hashString", "name", "status", "error", "percentDone", "totalSize", "rateDownload", "eta"}}}
		}
		raw, _ := json.Marshal(payload)
		for attempt := 0; attempt < 2; attempt++ {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(c).String(), bytes.NewReader(raw))
			if err != nil {
				return nil, errUpstream
			}
			req.Header.Set("Content-Type", "application/json")
			if c.Username != "" {
				req.SetBasicAuth(c.Username, c.Secret)
			}
			if sid != "" {
				req.Header.Set("X-Transmission-Session-Id", sid)
			}
			b, res, err := s.read(req)
			if err == nil {
				return b, nil
			}
			if res == nil || res.StatusCode != 409 || res.Header.Get("X-Transmission-Session-Id") == "" {
				return nil, err
			}
			sid = res.Header.Get("X-Transmission-Session-Id")
			if len(sid) > 4096 {
				return nil, errUpstream
			}
		}
		return nil, errUpstream
	}
	type response struct {
		Torrents []transmissionRecord `json:"torrents"`
	}
	type envelope struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
		Error   *struct {
			Code int `json:"code"`
		} `json:"error"`
		Arguments *response `json:"arguments"`
	}
	b, err := call(true)
	if err != nil {
		return nil, false, err
	}
	var env envelope
	if json.Unmarshal(b, &env) != nil {
		return nil, false, errUpstream
	}
	var records []transmissionRecord
	if env.JSONRPC == "2.0" && env.Error == nil {
		var r response
		if json.Unmarshal(env.Result, &r) != nil {
			return nil, false, errUpstream
		}
		records = r.Torrents
	} else {
		// Old servers return a string result (often "method name not
		// recognized") when presented with the newer envelope.
		var legacyResult string
		if !(env.JSONRPC == "2.0" && env.Error != nil && (env.Error.Code == -32601 || env.Error.Code == -32600 || env.Error.Code == -32602)) && json.Unmarshal(env.Result, &legacyResult) != nil {
			return nil, false, errUpstream
		}
		b, err = call(false)
		if err != nil {
			return nil, false, err
		}
		env = envelope{}
		if json.Unmarshal(b, &env) != nil || json.Unmarshal(env.Result, &legacyResult) != nil || legacyResult != "success" || env.Arguments == nil {
			return nil, false, errUpstream
		}
		records = env.Arguments.Torrents
	}
	if records == nil {
		return nil, false, errUpstream
	}
	items := []contract.AcquisitionTransfer{}
	seen := map[string]bool{}
	for _, r := range records {
		if r.ModernHash != "" {
			r.Hash = r.ModernHash
			r.Progress = r.ModernProgress
			r.Size = r.ModernSize
			r.Rate = r.ModernRate
		}
		if r.Hash == "" || r.Name == "" || seen[r.Hash] {
			continue
		}
		seen[r.Hash] = true
		items = append(items, observed(c, r.Hash, r.Name, transmissionState(r.Status, r.Error), r.Progress, r.Size, r.Rate, r.ETA))
		if len(items) == maxTransfers {
			break
		}
	}
	return items, len(records) > maxTransfers, nil
}

type sabRecord struct {
	ID         string          `json:"nzo_id"`
	Name       string          `json:"filename"`
	Status     string          `json:"status"`
	Percentage json.RawMessage `json:"percentage"`
	MB         json.RawMessage `json:"mb"`
	TimeLeft   string          `json:"timeleft"`
}

func scalarFloat(raw json.RawMessage) *float64 {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		s = string(raw)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return nil
	}
	return &n
}
func scaled(raw json.RawMessage, multiplier float64) *int64 {
	n := scalarFloat(raw)
	if n == nil || *n*multiplier >= float64(math.MaxInt64) {
		return nil
	}
	v := int64(*n * multiplier)
	return &v
}
func sabState(v string) string {
	switch strings.ToLower(v) {
	case "downloading", "fetching":
		return "downloading"
	case "queued", "waiting", "grabbing":
		return "queued"
	case "paused":
		return "paused"
	case "verifying", "repairing", "extracting":
		return "checking"
	case "completed":
		return "completed"
	case "failed":
		return "failed"
	default:
		return "unknown"
	}
}
func timeLeft(v string) *int64 {
	parts := strings.Split(v, ":")
	if len(parts) != 3 {
		return nil
	}
	var total int64
	for _, p := range parts {
		n := number(p)
		if n == nil || *n > 2400000 {
			return nil
		}
		total = total*60 + *n
	}
	return eta(&total)
}
func (s *Service) sabTransfers(ctx context.Context, c savedConnection) ([]contract.AcquisitionTransfer, bool, error) {
	u := endpoint(c)
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/api") {
		u = u.JoinPath("api")
	}
	u.RawQuery = url.Values{"mode": {"queue"}, "output": {"json"}, "apikey": {c.Secret}, "start": {"0"}, "limit": {strconv.Itoa(maxTransfers + 1)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, false, errUpstream
	}
	b, _, err := s.read(req)
	if err != nil {
		return nil, false, err
	}
	var response struct {
		Queue *struct {
			Slots  []sabRecord `json:"slots"`
			Total  *int        `json:"noofslots_total"`
			Paused bool        `json:"paused"`
		} `json:"queue"`
	}
	if json.Unmarshal(b, &response) != nil || response.Queue == nil || response.Queue.Slots == nil {
		return nil, false, errUpstream
	}
	items := []contract.AcquisitionTransfer{}
	seen := map[string]bool{}
	for _, r := range response.Queue.Slots {
		if r.ID == "" || r.Name == "" || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		p := scalarFloat(r.Percentage)
		if p != nil {
			*p /= 100
		}
		state := sabState(r.Status)
		if response.Queue.Paused && (state == "downloading" || state == "queued") {
			state = "paused"
		}
		// SAB exposes queue aggregate speed, not a trustworthy per-job rate.
		items = append(items, observed(c, r.ID, r.Name, state, p, scaled(r.MB, 1024*1024), nil, timeLeft(r.TimeLeft)))
		if len(items) == maxTransfers {
			break
		}
	}
	truncated := len(response.Queue.Slots) > maxTransfers || response.Queue.Total != nil && *response.Queue.Total > maxTransfers
	return items, truncated, nil
}
