package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Keep the provider URL and credentials within the search adapter. A client
// receives only a validated NZB, never a URL to retrieve on Cask's behalf.
type NZBSource interface {
	FetchNZB(context.Context, Connection, string) ([]byte, error)
}
type NZBClient interface {
	SubmitNZB(context.Context, Connection, string, []byte) contract.MovieResult
}

func downloadURL(c Connection, raw string) string {
	base := endpoint(c)
	if raw == "" || len(raw) > 8192 || base == nil || strings.ContainsAny(raw, "\\\r\n") {
		return ""
	}
	u, err := base.Parse(raw)
	if err != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return ""
	}
	return u.String()
}

func (s *indexerAdapter) FetchNZB(ctx context.Context, c Connection, raw string) ([]byte, error) {
	target := downloadURL(c, raw)
	if s.protocol != "usenet" || target == "" {
		return nil, errUpstream
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, errUpstream
	}
	req.Header.Set("Accept", "application/x-nzb, application/xml, text/xml")
	data, _, err := s.read(req)
	if err != nil {
		return nil, errUpstream
	}
	return data, nil
}

func validNZB(data []byte) bool {
	if len(data) == 0 || len(data) > maxBodyBytes {
		return false
	}
	var doc struct {
		XMLName xml.Name `xml:"nzb"`
		Files   []struct {
			Segments []string `xml:"segments>segment"`
		} `xml:"file"`
	}
	if parseXML(data, &doc) != nil || len(doc.Files) == 0 {
		return false
	}
	for _, f := range doc.Files {
		if len(f.Segments) == 0 {
			return false
		}
		for _, segment := range f.Segments {
			if strings.TrimSpace(segment) == "" {
				return false
			}
		}
	}
	return true
}

func sabURL(c Connection, mode string, params url.Values) string {
	u := endpoint(c)
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/api") {
		u = u.JoinPath("api")
	}
	params.Set("mode", mode)
	params.Set("output", "json")
	params.Set("apikey", c.Secret)
	u.RawQuery = params.Encode()
	return u.String()
}

type sabSlot struct {
	Percentage json.RawMessage `json:"percentage"`
	ID         string          `json:"nzo_id"`
	Status     string          `json:"status"`
	Storage    string          `json:"storage"`
}

func (s *sabAdapter) slots(ctx context.Context, c Connection, mode, key, value string) ([]sabSlot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sabURL(c, mode, url.Values{key: {value}, "limit": {"2"}}), nil)
	if err != nil {
		return nil, errUpstream
	}
	b, _, err := s.read(req)
	if err != nil {
		return nil, err
	}
	var reply map[string]struct {
		Slots []sabSlot `json:"slots"`
	}
	if json.Unmarshal(b, &reply) != nil || reply[mode].Slots == nil {
		return nil, errUpstream
	}
	return reply[mode].Slots, nil
}

var sabID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,100}$`)
var punctuation = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func (s *sabAdapter) SubmitNZB(ctx context.Context, c Connection, title string, data []byte) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Could not verify the NZB or SABnzbd queue and history."}
	name := strings.Trim(punctuation.ReplaceAllString(title, "."), ".")
	if !c.AllowSubmissions || len(name) == 0 || len(name) > 200 || !validNZB(data) {
		return blocked
	}
	for _, mode := range []string{"queue", "history"} {
		found, err := s.slots(ctx, c, mode, "search", name)
		if err != nil {
			return blocked
		}
		if len(found) > 0 {
			return contract.MovieResult{Status: "blocked", Message: "A matching release is already in SABnzbd's queue or history."}
		}
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("nzbfile", name+".nzb")
	if err != nil {
		return blocked
	}
	if _, err = part.Write(data); err != nil || form.Close() != nil {
		return blocked
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sabURL(c, "addfile", url.Values{"nzbname": {name}}), &body)
	if err != nil {
		return blocked
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	b, _, err := s.read(req)
	var reply struct {
		Status bool     `json:"status"`
		IDs    []string `json:"nzo_ids"`
	}
	if err != nil || json.Unmarshal(b, &reply) != nil || !reply.Status || len(reply.IDs) != 1 || !sabID.MatchString(reply.IDs[0]) {
		return contract.MovieResult{Status: "needs_review", Message: "SABnzbd did not confirm one job. Check its queue before retrying."}
	}
	return contract.MovieResult{Status: "submitted", Message: "Sent to SABnzbd. Follow progress in Activity.", Hash: reply.IDs[0]}
}

func (s *sabAdapter) CompletedFile(ctx context.Context, c Connection, id string) contract.TransferFile {
	bad := contract.TransferFile{Status: "unavailable"}
	if !c.AllowSubmissions || !sabID.MatchString(id) {
		return bad
	}
	for _, mode := range []string{"queue", "history"} {
		slots, err := s.slots(ctx, c, mode, "nzo_ids", id)
		if err != nil {
			return bad
		}
		if len(slots) == 0 {
			continue
		}
		if len(slots) != 1 || slots[0].ID != id {
			return bad
		}
		entry := slots[0]
		switch sabState(entry.Status) {
		case "downloading":
			if p := scalarFloat(entry.Percentage); p != nil && mode == "queue" {
				return waitingTransfer(*p / 100)
			}
		case "failed":
			return contract.TransferFile{Status: "failed"}
		case "completed":
			if mode == "history" {
				dir := strings.TrimRight(entry.Storage, "/")
				if !path.IsAbs(dir) || dir == "" || path.Clean(dir) != dir || strings.ContainsAny(dir, "\\\x00") {
					return contract.TransferFile{Status: "invalid"}
				}
				return contract.TransferFile{Status: "ready", Directory: path.Dir(dir), Path: path.Base(dir), Usenet: true}
			}
		}
		return contract.TransferFile{Status: "waiting"}
	}
	return bad
}
