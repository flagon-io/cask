package acquisition

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

func TestRSSCookiePersistence(t *testing.T) {
	const cookie = "uid=27; session=fixture-session"
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	id, err := ident.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	in := contract.AcquisitionConnectionWrite{AcquisitionConnectionConfig: contract.AcquisitionConnectionConfig{Name: "Feed", Kind: "torrent_rss", URL: "https://fixture.invalid/feed", Enabled: true, RSSCookie: cookie}}
	for _, change := range []func(*contract.AcquisitionConnectionWrite){
		func(v *contract.AcquisitionConnectionWrite) { v.Kind = "torznab" },
		func(v *contract.AcquisitionConnectionWrite) { v.URL = "http://fixture.invalid/feed" },
		func(v *contract.AcquisitionConnectionWrite) { v.Secret = "another" },
		func(v *contract.AcquisitionConnectionWrite) { v.ClearSecret = true },
		func(v *contract.AcquisitionConnectionWrite) { v.FlareSolverrURL = "https://proxy.invalid" },
		func(v *contract.AcquisitionConnectionWrite) { v.Username = "name" },
	} {
		v := in
		change(&v)
		if _, err = s.Put(id, v); err == nil || strings.Contains(err.Error(), "fixture-session") {
			t.Fatal("accepted invalid cookie or exposed secret")
		}
	}
	saved, err := s.Put(id, in)
	if err != nil || !saved.HasRSSCookie || !saved.HasSecret {
		t.Fatal("save", err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	public, err := json.Marshal(s.Connections())
	if err != nil || strings.Contains(string(public), "fixture-session") {
		t.Fatal("exposed cookie")
	}
	in.Revision = saved.Revision
	in.RSSCookie = ""
	in.Name = "Renamed"
	saved, err = s.Put(id, in)
	if err != nil || !saved.HasRSSCookie {
		t.Fatal("lost session on edit", err)
	}
	stored, _ := s.connection(id)
	if stored.driverConnection().RSSCookie != cookie || stored.driverConnection().Secret != "" {
		t.Fatal("cookie stored as API key")
	}
	in.Revision = saved.Revision
	in.URL = "https://other.invalid/feed"
	if _, err = s.Put(id, in); err == nil {
		t.Fatal("allowed silent credential reuse")
	}
	in.URL = saved.URL
	in.Secret = "new-key"
	saved, err = s.Put(id, in)
	if err != nil || saved.HasRSSCookie || !saved.HasSecret {
		t.Fatal("credential switch", err)
	}
	stored, _ = s.connection(id)
	if stored.driverConnection().RSSCookie != "" || stored.driverConnection().Secret != "new-key" {
		t.Fatal("old cookie retained")
	}
	in.Revision = saved.Revision
	in.Secret = ""
	in.RSSCookie = cookie
	saved, err = s.Put(id, in)
	if err != nil || !saved.HasRSSCookie {
		t.Fatal("switch to cookie", err)
	}
	in.Revision = saved.Revision
	in.RSSCookie = ""
	in.ClearSecret = true
	saved, err = s.Put(id, in)
	if err != nil || saved.HasRSSCookie || saved.HasSecret {
		t.Fatal("credential clear", err)
	}
}
