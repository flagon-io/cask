package adapter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Send validated NZB content directly. Never delegate URL fetching or send
// indexer credentials to the download client.
func (s *nzbgetAdapter) call(ctx context.Context, c Connection, method string, params []any, output any) error {
	u := endpoint(c)
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/jsonrpc") {
		u = u.JoinPath("jsonrpc")
	}
	body, err := json.Marshal(map[string]any{"method": method, "params": params, "id": 1})
	if err != nil {
		return errUpstream
	}
	req, err := http.NewRequestWithContext(ctx, "POST", u.String(), bytes.NewReader(body))
	if err != nil {
		return errUpstream
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Secret)
	}
	raw, _, err := s.read(req)
	if err != nil {
		return err
	}
	var reply struct {
		ID     int
		Result json.RawMessage
		Error  json.RawMessage
	}
	if json.Unmarshal(raw, &reply) != nil || reply.ID != 1 || len(reply.Error) > 0 && string(reply.Error) != "null" || json.Unmarshal(reply.Result, output) != nil {
		return errUpstream
	}
	return nil
}

type nzbgetJob struct {
	Category                                                    string
	NZBID                                                       int64
	NZBName, Name, NZBFilename, Kind, Status, FinalDir, DestDir string
	FileSizeHi, FileSizeLo, RemainingSizeHi, RemainingSizeLo    *uint32
}

func (j nzbgetJob) title() string {
	if j.NZBName != "" {
		return j.NZBName
	}
	return j.Name
}

func (j nzbgetJob) key() string {
	// Numeric IDs can be recycled after a queue reset. Pin both the ID and
	// the original release filename, independently of the display name.
	return OpaqueID("nzbget:"+strconv.FormatInt(j.NZBID, 10), path.Base(j.NZBFilename))
}

func (s *nzbgetAdapter) jobs(ctx context.Context, c Connection, history bool) ([]nzbgetJob, error) {
	method, params := "listgroups", []any{}
	if history {
		method, params = "history", []any{false}
	}
	var jobs []nzbgetJob
	if err := s.call(ctx, c, method, params, &jobs); err != nil {
		return nil, err
	}
	if jobs == nil {
		return nil, errUpstream
	}
	ids := map[int64]bool{}
	for _, job := range jobs {
		if job.NZBID <= 0 || ids[job.NZBID] || job.title() == "" {
			return nil, errUpstream
		}
		ids[job.NZBID] = true
	}
	return jobs, nil
}

func nzbgetState(status string) string {
	switch status {
	case "QUEUED", "PP_QUEUED":
		return "queued"
	case "PAUSED":
		return "paused"
	case "DOWNLOADING", "FETCHING":
		return "downloading"
	case "LOADING_PARS", "VERIFYING_SOURCES", "REPAIRING", "VERIFYING_REPAIRED", "RENAMING", "UNPACKING", "MOVING", "EXECUTING_SCRIPT", "PP_FINISHED":
		return "checking"
	}
	return "unknown"
}

func nzbgetBytes(hi, lo *uint32) *int64 {
	if hi == nil || lo == nil || *hi >= 1<<31 {
		return nil
	}
	n := int64(*hi)<<32 | int64(*lo)
	return &n
}

func (j nzbgetJob) progress() *float64 {
	total, left := nzbgetBytes(j.FileSizeHi, j.FileSizeLo), nzbgetBytes(j.RemainingSizeHi, j.RemainingSizeLo)
	if total == nil || left == nil || *total == 0 || *left > *total {
		return nil
	}
	p := float64(*total-*left) / float64(*total)
	return &p
}

// NZBGet can pause the entire queue while individual jobs remain queued.
// A failed status read must not discard a successful listgroups lookup.
func (s *nzbgetAdapter) queuePaused(ctx context.Context, c Connection) *bool {
	var state struct{ DownloadPaused *bool }
	if s.call(ctx, c, "status", []any{}, &state) != nil {
		return nil
	}
	return state.DownloadPaused
}

func (s *nzbgetAdapter) Observe(ctx context.Context, c Connection) ([]Transfer, bool, error) {
	jobs, err := s.jobs(ctx, c, false)
	if err != nil {
		return nil, false, err
	}
	items := make([]Transfer, 0, min(maxTransfers, len(jobs)))
	var paused *bool
	if len(jobs) > 0 {
		paused = s.queuePaused(ctx, c)
	}
	for _, j := range jobs[:min(maxTransfers, len(jobs))] {
		state := nzbgetState(j.Status)
		if paused != nil && *paused && (state == "queued" || state == "downloading") {
			state = "paused"
		}
		item := observed("usenet", j.key(), j.title(), state, j.progress(), nzbgetBytes(j.FileSizeHi, j.FileSizeLo), nil, nil)
		item.Category = j.Category
		items = append(items, item)
	}
	return items, len(jobs) > maxTransfers, nil
}

func nzbgetName(title string) string {
	return strings.Trim(punctuation.ReplaceAllString(title, "."), ".")
}

func (s *nzbgetAdapter) SubmitNZB(ctx context.Context, c Connection, title string, data []byte) contract.MovieResult {
	blocked := contract.MovieResult{Status: "blocked", Message: "Could not verify the NZB or NZBGet queue and history."}
	name := nzbgetName(title)
	if !c.AllowSubmissions || name == "" || len(name) > 200 || !validNZB(data) {
		return blocked
	}
	for _, history := range []bool{false, true} {
		jobs, err := s.jobs(ctx, c, history)
		if err != nil {
			return blocked
		}
		for _, j := range jobs {
			file := path.Base(j.NZBFilename)
			if strings.EqualFold(name, nzbgetName(j.title())) || strings.EqualFold(name, nzbgetName(strings.TrimSuffix(file, path.Ext(file)))) {
				return contract.MovieResult{Status: "blocked", Message: "This release already exists in NZBGet's queue or history."}
			}
		}
	}
	filename := name + ".nzb"
	params := []any{filename, base64.StdEncoding.EncodeToString(data), "", 0, false, false, "", 0, "SCORE", false, []any{}}
	var id int64
	review := contract.MovieResult{Status: "needs_review", Message: "Check NZBGet before retrying. Cask could not confirm the submitted job."}
	ctx, cancel := submissionContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return blocked
	}
	if s.call(ctx, c, "append", params, &id) != nil || id <= 0 {
		return review
	}
	key := nzbgetJob{NZBID: id, NZBFilename: filename}.key()
	if _, _, ok := s.find(ctx, c, key); !ok {
		return review
	}
	return contract.MovieResult{Status: "submitted", Message: "Sent to NZBGet. Follow progress in Activity.", Hash: key}
}

func (s *nzbgetAdapter) find(ctx context.Context, c Connection, key string) (nzbgetJob, bool, bool) {
	for _, history := range []bool{false, true} {
		jobs, err := s.jobs(ctx, c, history)
		if err != nil {
			break
		}
		for _, j := range jobs {
			if j.Kind == "NZB" && j.NZBFilename != "" && j.key() == key {
				return j, history, true
			}
		}
	}
	return nzbgetJob{}, false, false
}

func (s *nzbgetAdapter) CompletedFile(ctx context.Context, c Connection, key string) contract.TransferFile {
	unknown := contract.TransferFile{Status: "unavailable"}
	if !c.AllowSubmissions || len(key) != 64 {
		return unknown
	}
	j, history, ok := s.find(ctx, c, key)
	if !ok {
		return unknown
	}
	if !history {
		state := nzbgetState(j.Status)
		if state == "paused" {
			return contract.TransferFile{Status: "waiting", Paused: true}
		}
		if state == "queued" || state == "downloading" {
			// Only a confirmed running queue can advance the stall timer.
			if paused := s.queuePaused(ctx, c); paused != nil {
				if *paused {
					return contract.TransferFile{Status: "waiting", Paused: true}
				}
				if p := j.progress(); p != nil && j.Status == "DOWNLOADING" {
					return waitingTransfer(*p)
				}
			}
		}
		return contract.TransferFile{Status: "waiting"}
	}
	switch j.Status {
	case "SUCCESS/ALL", "SUCCESS/UNPACK", "SUCCESS/PAR", "SUCCESS/HEALTH":
		dir := j.FinalDir
		if dir == "" {
			dir = j.DestDir
		}
		dir = strings.TrimRight(dir, "/")
		if dir == "" || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: dir}) {
			return contract.TransferFile{Status: "invalid"}
		}
		return contract.TransferFile{Status: "ready", Directory: path.Dir(dir), Path: path.Base(dir), Usenet: true}
	}
	if strings.HasPrefix(j.Status, "FAILURE/") {
		return contract.TransferFile{Status: "failed"}
	}
	return contract.TransferFile{Status: "ambiguous"}
}
