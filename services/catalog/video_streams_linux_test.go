package catalog

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func TestIndexedStreamInspections(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	root, config := t.TempDir(), filepath.Join(t.TempDir(), "config.json")
	service := func() *Service { return &Service{library: root, configPath: config} }
	s := service()
	request := func(method, path, body string, status int) contract.VideoIndexPage {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/v1/video-index"+path, strings.NewReader(body))
		r.Header.Set("X-Cask-Admin", "true")
		r.Header.Set("X-Cask-Viewer", "admin")
		s.serveVideoIndex(w, r)
		if w.Code != status {
			t.Fatal(method, path, w.Code, w.Body.String())
		}
		var page contract.VideoIndexPage
		if method != "PUT" && status == 200 && json.Unmarshal(w.Body.Bytes(), &page) != nil {
			t.Fatal("invalid report")
		}
		return page
	}
	run := func() {
		t.Helper()
		if err := s.scheduledStreams(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	const movie = "Movies/Arrival (2016).mkv"
	const episode = "TV/Show/Show.S01E01.mkv"
	const commentary = "TV/Show/Show.S01E02.mkv"
	for _, file := range []string{movie, episode, commentary} {
		path := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=320x180:rate=2"}
		if file != episode {
			args = append(args, "-f", "lavfi", "-i", "sine=frequency=440")
		}
		if file == commentary {
			args = append(args, "-metadata:s:a:0", "title=Director Commentary")
		}
		args = append(args, "-t", "1", "-c:v", "mpeg4", "-threads", "1", "-c:a", "aac", path)
		if out, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	collectionFile(t, root, "Movies/Invalid.webm")
	request("POST", "", "", 200)
	request("PUT", "", `{"interval":"daily","revision":0}`, 200)
	run()
	if p := request("GET", "?view=unchecked", "", 200); p.Total != 4 || p.Unchecked != 4 || p.Settings.Streams == nil || *p.Settings.Streams {
		t.Fatal(p)
	}
	request("PUT", "", `{"interval":"daily","revision":1,"streams":true}`, 200)
	request("PUT", "", `{"interval":"manual","revision":1}`, 412)
	request("PUT", "", `{"interval":"hourly","revision":2}`, 200)
	run()
	page := request("GET", "?view=all", "", 200)
	if page.Unchecked != 0 || page.Total != 4 || page.StreamWarnings != 3 {
		t.Fatal(page)
	}
	for _, e := range page.Entries {
		v := e.Streams
		if v == nil || v.Checked == "" {
			t.Fatal(e)
		}
		switch e.File {
		case movie:
			if v.State != "ok" || v.Video != "mpeg4" || v.Audio != "aac" || v.Width != 320 || v.Height != 180 {
				t.Fatal(v)
			}
		case episode, commentary:
			if v.State != "no_audio" || v.Audio != "" || (e.File == commentary) != (v.AudioTracks == 1) {
				t.Fatal(e.File, v)
			}
		default:
			if v.State != "unknown" {
				t.Fatal(v)
			}
		}
	}
	s = service()
	run()
	for i, e := range request("GET", "?view=all", "", 200).Entries {
		if e.Streams == nil || e.Streams.Checked != page.Entries[i].Streams.Checked {
			t.Fatal("repeated a recent probe", e)
		}
	}
	if p := request("GET", "?view=streams&q=show", "", 200); p.Total != 2 {
		t.Fatal(p)
	}
	if p := request("GET", "?view=changes", "", 200); p.Total != 0 {
		t.Fatal("inspection created false changes", p)
	}
	request("PUT", "", `{"interval":"manual","revision":3,"streams":true}`, 200)
	path := filepath.Join(root, movie)
	outside := filepath.Join(t.TempDir(), "original.mkv")
	if err := os.Rename(path, outside); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	p := request("POST", "/streams?view=streams&q=arrival", "", 200)
	if p.Total != 1 || p.Entries[0].Streams.State != "rescan" || p.Entries[0].Streams.Video != "" {
		t.Fatal("retained invalid stream result", p)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, episode), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	request("POST", "", "", 200)
	run()
	p = request("GET", "?view=unchecked", "", 200)
	if *p.Settings.Streams || p.Total != 1 || p.Entries[0].File != episode || p.Entries[0].Streams != nil || p.Missing != 1 || p.StreamWarnings != 2 {
		t.Fatal(p)
	}
	if p := request("GET", "?view=missing", "", 200); p.Total != 1 || p.Entries[0].Streams != nil {
		t.Fatal(p)
	}
}
