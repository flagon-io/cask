package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Keep a small, immutable report for viewers. Polls never walk the library,
// wait on a scan transaction, query an integration or open the file history.
func (s *Service) publishVideoScan(ctx context.Context, db *sql.DB) {
	status := contract.VideoScan{State: "waiting"}
	var failed bool
	err := db.QueryRowContext(ctx, "SELECT cadence,scanned,failed FROM settings WHERE id=1").Scan(&status.Interval, &status.LastScan, &failed)
	if err == nil {
		err = db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE kind='movie'),count(*) FILTER (WHERE kind='series'),count(*) FILTER (WHERE issue<>'') FROM files WHERE change<>'missing'`).Scan(&status.Movies, &status.Episodes, &status.Issues)
	}
	if status.Interval == "watch" {
		status.WatchStatus = s.videoWatchStatus
		if status.WatchStatus == "" {
			status.WatchStatus = "starting"
		}
	}
	if err != nil || failed {
		status.State = "unavailable"
	} else if status.LastScan != "" {
		status.State = "ready"
	}
	s.videoSummary.Store(&status)
}

func (s *Service) serveVideoScan(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	status := contract.VideoScan{State: "scanning"}
	if s.library == "" || s.configPath == "" {
		status.State = "disabled"
	} else if current := s.videoSummary.Load(); current != nil {
		status = *current
	}
	if s.videoScanning.Load() {
		status.State = "scanning"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(status)
}
