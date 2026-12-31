package acquisition

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestTransferObservationBoundaries(t *testing.T) {
	var stage atomic.Int32
	var polls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v2/torrents/info" {
			t.Error("unexpected request")
			w.WriteHeader(404)
			return
		}
		polls.Add(1)
		i := stage.Load()
		json.NewEncoder(w).Encode([]map[string]any{{"hash": "test", "name": "Movie", "category": []string{"review", "transient", "ready", "ready"}[i], "tags": "indie", "state": []string{"downloading", "error", "downloading", "downloading"}[i]}})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	put(t, s, "qbittorrent", server.URL, "", "qbt_1234567890123456789012345678")
	read := func(query string) contract.AcquisitionTransferOverview {
		p, err := s.queuePage(t.Context(), 50, 0, query, "")
		if err != nil || p.HistoryUnsaved {
			t.Fatal("queue", err)
		}
		return p
	}
	first := read("review")
	if len(first.Items) != 1 || len(first.History) != 1 {
		t.Fatal(first)
	}
	stage.Store(1)
	if p := read("transient"); len(p.Items) != 0 || len(p.History) != 0 || polls.Load() != 1 {
		t.Fatal("cache fabricated a transition", p)
	}
	stage.Store(2)
	s = open()
	if p := read("indie"); len(p.History) != 2 || p.History[0].Category != "ready" || p.History[1].Category != "review" || p.History[0].ID != first.Items[0].ID {
		t.Fatal("category change absent", p)
	}
	stage.Store(3)
	s = open()
	if p := read("indie"); len(p.History) != 2 || polls.Load() != 3 {
		t.Fatal("restart duplicated observation", p)
	}
	if p := read("review"); len(p.Items) != 0 || len(p.History) != 1 {
		t.Fatal("lost historical category", p)
	}
	if p := read("failed"); len(p.History) != 0 {
		t.Fatal("invented unseen failure", p)
	}
}

func TestDelugeTransferHistory(t *testing.T) {
	var stage atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct{ Method string }
		if json.NewDecoder(r.Body).Decode(&rpc) != nil {
			t.Error("bad request")
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "session-credential"})
		case "web.connected":
		case "core.get_torrents_status":
			records := map[string]any{}
			i := stage.Load()
			if i < 3 {
				records["private-hash"] = map[string]any{"state": []string{"Error", "Seeding", "Seeding"}[i], "ratio": []float64{0, 1.25, 1.5}[i], "name": "Movie private-password", "label": "family"}
			}
			result = records
		default:
			t.Error(rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "acquisition.json")
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	c := put(t, s, "deluge", server.URL, "", "private-password")
	read := func(query string) contract.AcquisitionTransferOverview {
		p, err := s.queuePage(t.Context(), 50, 0, query, "")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := read("failed")
	if len(first.History) != 1 || first.History[0].Status != "failed" || first.History[0].ShareRatio == nil || *first.History[0].ShareRatio != 0 {
		t.Fatal(first)
	}
	id := first.Items[0].ID
	for i, want := range []int{1, 2, 3, 3} {
		stage.Store(int32(i))
		s = open()
		page := read(id)
		if len(page.History) != want || page.HistoryUnsaved {
			t.Fatal(i, page)
		}
	}
	p := read("family Movie")
	if len(p.Items) != 0 || *p.Total != 0 || len(p.History) != 3 || *p.History[0].ShareRatio != 1.5 || *p.History[1].ShareRatio != 1.25 || p.History[2].ObservedAt != first.ObservedAt {
		t.Fatal(p)
	}
	if len(read("failed").History) != 1 || len(read("unrelated").History) != 0 {
		t.Fatal("filters lost")
	}
	data, err := os.ReadFile(path + ".transfers")
	if err != nil || strings.Contains(string(data), "private-") || strings.Contains(string(data), "session-credential") {
		t.Fatal("unsafe history")
	}
	if err := s.Delete(c.ID, c.Revision); err != nil {
		t.Fatal(err)
	}
	if len(read(id).History) != 0 {
		t.Fatal("history leaked after client deletion")
	}
}

func TestRatioRules(t *testing.T) {
	var stage atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct{ Method string }
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			t.Error(err)
			return
		}
		var result any = true
		switch rpc.Method {
		case "auth.login":
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "fixture"})
		case "web.connected":
		case "core.get_torrents_status":
			i := stage.Load()
			row := map[string]any{"state": "Seeding", "name": "Film ratio:remove", "seeding_time": i * 3600, "stop_ratio": 2}
			if i > 0 {
				row["stop_at_ratio"] = i != 1
			}
			if i > 2 {
				row["remove_at_ratio"] = i > 3
			}
			if i > 4 {
				row["stop_ratio"] = 2.001
			}
			result = map[string]any{"hash": row}
		default:
			t.Error("unexpected client change", rpc.Method)
		}
		json.NewEncoder(w).Encode(map[string]any{"id": 1, "result": result})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	put(t, s, "deluge", srv.URL, "", "fixture")
	for i, want := range []string{"", "continue", "stop", "pause", "remove", "remove", "remove"} {
		stage.Store(int32(i))
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.queuePage(t.Context(), 50, 0, "", "")
		if err != nil || len(page.Items) != 1 || len(page.History) != min(i+1, 6) {
			t.Fatal(i, page, err)
		}
		item := page.Items[0]
		if item.RatioAction != want || page.History[0].RatioAction != want || item.SeedingSeconds == nil || *item.SeedingSeconds != int64(i*3600) || (item.StopRatio == nil) != (i < 2) {
			t.Fatal(i, item)
		}
		filtered, err := s.queuePage(t.Context(), 50, 0, "ratio:remove Film", "")
		if err != nil || (len(filtered.Items) > 0) != (i >= 4) {
			t.Fatal(i, filtered, err)
		}
		if i == 6 && (len(filtered.History) != 2 || *filtered.History[0].StopRatio != 2.001 || *filtered.History[1].StopRatio != 2) {
			t.Fatal(filtered)
		}
	}
}

func TestHistoryWriteFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acquisition.json")
	if err := os.Mkdir(path+".transfers", 0700); err != nil {
		t.Fatal(err)
	}
	s := &Service{path: path}
	c := savedConnection{AcquisitionConnection: contract.AcquisitionConnection{ID: "client"}}
	item := contract.AcquisitionTransfer{ConnectionID: c.ID, Protocol: "torrent", ID: "job", Status: "failed"}
	observe := func() contract.AcquisitionTransferOverview {
		out := contract.AcquisitionTransferOverview{Items: []contract.AcquisitionTransfer{item}}
		s.recordTransfers([]savedConnection{c}, &out)
		return out
	}
	if out := observe(); !out.HistoryUnsaved || len(out.History) != 1 {
		t.Fatal(out)
	}
	if err := os.Remove(path + ".transfers"); err != nil {
		t.Fatal(err)
	}
	if out := observe(); out.HistoryUnsaved || len(out.History) != 1 {
		t.Fatal(out)
	}
}

func TestHistoryRetainsFailuresDuringRatioChurn(t *testing.T) {
	s := &Service{}
	c := savedConnection{AcquisitionConnection: contract.AcquisitionConnection{ID: "client"}}
	old := savedChange{Binding: c.binding(), TransferChange: contract.TransferChange{ConnectionID: c.ID, Status: "seeding", ID: "job"}}
	for range 2100 {
		s.history = append(s.history, old)
	}
	old.Status = "failed"
	for range 1100 {
		s.history = append(s.history, old)
	}
	out := contract.AcquisitionTransferOverview{}
	s.recordTransfers([]savedConnection{c}, &out)
	if len(out.History) != 3000 || out.History[1999].Status != "seeding" || out.History[2000].Status != "failed" {
		t.Fatal("failure retention was lost")
	}
}
