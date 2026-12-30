package acquisition

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Exercise the actual Torznab adapter and durable counter on each page.
// Burst feed requests keep arriving after reaching the feed ceiling.
func TestMixedBacklogThroughput(t *testing.T) {
	var feeds, packs, titles, manual atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch q := r.URL.Query().Get("q"); q {
		case "":
			feeds.Add(1)
		case "Series S02":
			packs.Add(1)
		case "Series S02E01", "Film 2025":
			titles.Add(1)
		case "Manual":
			manual.Add(1)
		default:
			t.Error("unexpected query", q)
		}
		fmt.Fprint(w, "<rss><channel></channel></rss>")
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "state")
	hour := time.Now().UTC().Truncate(time.Hour).Add(time.Hour)
	now := hour
	open := func() *Service {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		s.budgetClock = func() time.Time { return now }
		return s
	}
	s := open()
	id, _ := ident.NewV7()
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Shared", URL: srv.URL, Enabled: true, Kind: "torznab", HourlyQueries: 240, InteractiveReserve: 20, FeedHourlyLimit: 221, Secret: "fixture"}}
	if _, err := s.Put(id, in); err == nil {
		t.Fatal("feed could spend the reserve")
	}
	in.FeedHourlyLimit = 60
	if _, err := s.Put(id, in); err != nil {
		t.Fatal(err)
	}
	c, _ := s.connection(id)
	for window := range 3 {
		feeds.Store(0)
		packs.Store(0)
		titles.Store(0)
		manual.Store(0)
		start := time.Now()
		ctx := t.Context()
		var held atomic.Int32
		for turn := range 80 {
			now = hour.Add(time.Duration(turn) * 45 * time.Second)
			if turn == 40 {
				s = open()
				in.Name = fmt.Sprintf("Renamed %d", window)
				in.Revision = c.Revision
				if _, err := s.Put(id, in); err != nil {
					t.Fatal(err)
				}
				c, _ = s.connection(id)
			}
			rule := &contract.MovieRule{SourceBinding: c.binding()}
			var wg sync.WaitGroup
			for _, kind := range []string{"movie", "series"} {
				wg.Go(func() {
					page, err := s.feedPage(ctx, contract.FeedQuery{SourceBinding: c.binding(), Kind: kind})
					if err != nil {
						t.Error(err)
					}
					if page.BudgetResetsAt != "" {
						if page.BudgetResetsAt != hour.Add(time.Hour).Format(time.RFC3339) {
							t.Error("incorrect budget reset")
						}
						held.Add(1)
					}
				})
			}
			for _, pack := range []bool{false, true} {
				wg.Go(func() {
					q := contract.MovieSearch{Title: "Series", Year: "2025", Season: 2, Episode: 1, SeasonPack: pack, Quality: "1080p", Rule: rule, RequestID: "automatic"}
					if !pack && turn%2 == 0 {
						q.Title, q.Season, q.Episode = "Film", 0, 0
					}
					if opts, _, _ := s.movieOptions(ctx, q); opts.Sources != 1 || opts.Unavailable != 0 {
						t.Error("search starved", opts)
					}
				})
			}
			wg.Wait()
		}
		if opts, _, _ := s.movieOptions(ctx, contract.MovieSearch{Title: "Film", Year: "2025", Rule: &contract.MovieRule{SourceBinding: c.binding()}, RequestID: "automatic"}); opts.QueryRetryAt == "" {
			t.Fatal("manual reserve not protected")
		}
		for range 20 {
			if _, err := s.Search(ctx, "Manual", id, 0, 10, 0); err != nil {
				t.Fatal(err)
			}
		}
		s = open()
		current, _ := s.connection(id)
		t.Logf("80 mixed rounds in %v with restart and edit: %d feed, %d pack, %d title, %d manual, %d feed holds", time.Since(start), feeds.Load(), packs.Load(), titles.Load(), manual.Load(), held.Load())
		if held.Load() != 100 || feeds.Load() != 60 || packs.Load() != 80 || titles.Load() != 80 || manual.Load() != 20 || current.FeedUsed != 60 || current.PackUsed != 80 || current.TitleUsed != 80 || current.InteractiveUsed != 20 || current.QueriesUsed != 240 {
			t.Fatal("unexpected source usage", current.FeedUsed, current.PackUsed, current.TitleUsed, current.InteractiveUsed, current.QueriesUsed)
		}
		hour = hour.Add(time.Hour)
		now = hour
		next := s.Connections().Items[0]
		if next.FeedUsed+next.PackUsed+next.TitleUsed+next.QueriesUsed+next.InteractiveUsed != 0 {
			t.Fatal("stale usage after reset")
		}
	}
}
