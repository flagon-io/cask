package acquisition

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestSourceTagSearch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	open := func() *Service {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/selected") || strings.Contains(r.URL.RawQuery, "cinema") {
			t.Error("contacted an unselected indexer or sent a local tag upstream")
		}
		reads.Add(1)
		w.Write([]byte("<rss><channel/></rss>"))
	}))
	defer server.Close()
	for _, group := range []string{"selected1", "selected2", "disabled", "other"} {
		id, _ := ident.NewV7()
		in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{
			Name: group, Kind: "torznab", Enabled: group != "disabled", URL: server.URL + "/" + group + "/api", SourceTags: []string{"cinema"},
		}}
		if group == "other" {
			in.SourceTags = []string{"cinema-hd"}
		}
		if _, err := s.Put(id, in); err != nil {
			t.Fatal(err)
		}
	}
	s = open()
	for _, source := range []string{"tag:", "tag:no-match", "tag:cinema!", "tag:" + strings.Repeat("a", 33)} {
		if _, err := s.Search(t.Context(), "Example", source, 0, 25, 0); err == nil {
			t.Fatal("accepted", source)
		}
	}
	out, err := s.Search(t.Context(), "Example", "tag:cinema", 0, 25, 0)
	if err != nil || len(out.Sources) != 2 || reads.Load() != 2 || out.Sources[0].Status != "connected" || out.Sources[1].Status != "connected" {
		t.Fatal(out.Sources, err, reads.Load())
	}
}

func TestSourceTagEditsPreserveBindings(t *testing.T) {
	s, err := Open("")
	if err != nil {
		t.Fatal(err)
	}
	c := put(t, s, "torznab", "https://indexer.test/api", "", "")
	original, _ := s.connection(c.ID)
	in := contract.AcquisitionConnectionWrite{Revision: c.Revision, AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{
		Name: c.Name, Kind: c.Kind, URL: c.URL, Enabled: true,
	}}
	for _, tags := range [][]string{{""}, {"invalid tag"}, {"movie", "movie"}, {"1", "2", "3", "4", "5", "6", "7", "8", "9"}} {
		in.SourceTags = tags
		if _, err := s.Put(c.ID, in); err == nil {
			t.Fatal("accepted", tags)
		}
	}
	in.SourceTags = []string{"uhd", "cinema"}
	updated, err := s.Put(c.ID, in)
	if err != nil || updated.Revision != 2 || !slices.Equal(updated.SourceTags, []string{"cinema", "uhd"}) {
		t.Fatal(updated, err)
	}
	if _, err := s.Put(c.ID, in); err == nil {
		t.Fatal("accepted stale revision")
	}
	updated.SourceTags[0] = "mutated"
	in.Revision = updated.Revision
	for _, tags := range [][]string{nil, {"cinema", "uhd"}} {
		in.SourceTags = tags
		got, err := s.Put(c.ID, in)
		if err != nil || got.Revision != 2 || !slices.Equal(got.SourceTags, []string{"cinema", "uhd"}) {
			t.Fatal(got, err)
		}
	}
	// The gateway serializes the write again before sending it to Acquisition.
	in.SourceTags = []string{}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var clear contract.AcquisitionConnectionWrite
	if err = json.Unmarshal(data, &clear); err != nil {
		t.Fatal(err)
	}
	cleared, err := s.Put(c.ID, clear)
	if err != nil || cleared.Revision != 3 || len(cleared.SourceTags) != 0 {
		t.Fatal(cleared, err)
	}
	current, _ := s.connection(c.ID)
	if current.binding() != original.binding() {
		t.Fatal("tag edit invalidated a pinned search")
	}
	in.Revision = cleared.Revision
	in.SourceTags = []string{"movies"}
	in.Priority = 3
	if _, err := s.Put(c.ID, in); err != nil {
		t.Fatal(err)
	}
	changed, _ := s.connection(c.ID)
	if changed.binding() == original.binding() {
		t.Fatal("settings change did not invalidate pinned search")
	}
}
