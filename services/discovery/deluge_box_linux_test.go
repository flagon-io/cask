package discovery

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flagon-io/cask/pkg/ident"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func TestDelugeWatchWholeBoxSet(t *testing.T) {
	for _, cmd := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(cmd); err != nil {
			t.Skip(cmd + " required")
		}
	}
	ctx := t.Context()
	dir := t.TempDir()
	base := filepath.Join(dir, "source.mkv")
	if b, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", base).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	data, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	if err := s.ConfigureImports("/done", dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	r := contract.Request{ID: strings.Repeat("a", 32), Status: "approved", Media: contract.Media{Kind: "series", TMDBID: 42, Title: "The Show", Year: "2019"}}
	st := delugeScope{automatic: true, watchSeasons: delugeSeasons{}, state: state{Requests: []contract.Request{r}}}
	client, _ := ident.NewV7()
	hash := strings.Repeat("d", 40)
	pick := contract.DelugeTransfer{ClientID: client, TransferID: acquisition.ObservationID(client, hash)}
	row := acquisition.DelugeSnapshot{Lookup: acquisition.TransferLookup{ClientID: client, ClientRevision: 1, ClientBinding: testMovieRule().ClientBinding, Hash: hash, SelectedDeluge: true}, File: acquisition.TransferFile{Status: "ambiguous", Directory: "/done"}}
	add := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		row.File.Videos = append(row.File.Videos, acquisition.TorrentVideo{Name: name, Path: name, Size: int64(len(data))})
	}
	for season := 1; season <= 13; season++ {
		list := contract.Season{Number: season}
		for ep := 1; ep <= 4; ep++ {
			list.Episodes = append(list.Episodes, contract.Episode{Number: ep, ProviderID: season*100 + ep, AirDate: "2020-01-01"})
			add(fmt.Sprintf("The.Show.S%02dE%02d.mkv", season, ep))
		}
		st.watchSeasons[[2]int{42, season}] = list
	}
	add("The.Show.S01E01.Alternate.mkv")
	matches, err := s.matchDelugeFiles(ctx, st, pick, row)
	if err != nil || len(matches) != 53 {
		t.Fatal("review", len(matches), err)
	}
	unique := uniqueDelugeFiles(matches)
	if len(unique) != 51 || unique[0].media.EpisodeNumber != 2 || unique[50].media.SeasonNumber != 13 || unique[50].media.EpisodeNumber != 4 {
		t.Fatal("ignored a late conflict or lost episode order", len(unique))
	}
	last := unique[50]
	candidates := s.videoCandidates(ctx, contract.Request{Media: last.media}, last.job, row.File)
	if len(candidates) != 1 || candidates[0].option.Key != last.job.VideoKey {
		t.Fatal("worker lost reviewed video", len(candidates))
	}
	ordinary := last.job
	ordinary.ManualSource = nil
	if got := s.videoCandidates(ctx, contract.Request{Media: last.media}, ordinary, row.File); len(got) != 0 {
		t.Fatal("widened failed-import picker")
	}
	if err := os.Remove(filepath.Join(dir, "The.Show.S01E01.Alternate.mkv")); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.matchDelugeFiles(ctx, st, pick, row); err == nil || len(changed) != 0 {
		t.Fatal("watch trusted partial review")
	}
}
