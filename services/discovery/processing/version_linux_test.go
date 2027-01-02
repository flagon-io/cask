package processing

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInspectAndExchange(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("requires ffmpeg")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("requires ffprobe")
	}
	downloads, library := t.TempDir(), t.TempDir()
	for _, size := range []string{"1280x720", "1920x1080", "720x480", "720x576"} {
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size="+size+":rate=1", "-frames:v", "1", "-c:v", "mpeg4", "-threads", "1", filepath.Join(downloads, size+".mkv"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	for size, quality := range map[string]string{"720x480": "480p", "720x576": "576p"} {
		var original Receipt
		m := Movie{Title: "SD Movie", Year: "2025", TMDBID: 22, Path: size + ".mkv", Receipt: &original}
		stat, err := os.Stat(filepath.Join(downloads, m.Path))
		if err != nil {
			t.Fatal(err)
		}
		m.Size = stat.Size()
		dst := t.TempDir()
		if err := Import(t.Context(), downloads, dst, m); err != nil {
			t.Fatal(err)
		}
		info, err := Inspect(t.Context(), dst, m)
		if err != nil || info.Quality != quality || info.File != original || !original.Matches(dst) {
			t.Fatal(size, info, err)
		}
	}
	for _, shared := range []bool{false, true} {
		var old, next, backup Receipt
		m := Movie{Title: "Show", Year: "2025", TMDBID: 21, Season: 1, Episode: 2, Receipt: &old, Shared: shared, Path: "1280x720.mkv"}
		stat, _ := os.Stat(filepath.Join(downloads, m.Path))
		m.Size = stat.Size()
		if err := Import(t.Context(), downloads, library, m); err != nil {
			t.Fatal(err)
		}
		info, err := Inspect(t.Context(), library, m)
		if err != nil || info.File != old || info.Quality != "720p" {
			t.Fatal(info, err)
		}
		alternate := filepath.Join(library, filepath.Dir(old.Path), "Other S01E01-E02.mkv")
		if err := os.Link(filepath.Join(library, old.Path), alternate); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(t.Context(), library, m); err == nil {
			t.Fatal("ambiguous local identity accepted")
		}
		if err := os.Remove(alternate); err != nil {
			t.Fatal(err)
		}
		m.Previous, m.Receipt, m.Backup, m.VerifiedQuality = &old, &next, &backup, "1080p"
		if err := Import(t.Context(), downloads, library, m); err != ErrQuality || !old.Matches(library) {
			t.Fatal("accepted mislabeled replacement", err)
		}
		m.Path = "1920x1080.mkv"
		stat, _ = os.Stat(filepath.Join(downloads, m.Path))
		m.Size = stat.Size()
		m.PreviousQuality = "1080p"
		if err := Import(t.Context(), downloads, library, m); err != ErrBaseline || !old.Matches(library) || backup.Path != "" || next.Path != "" {
			t.Fatal("accepted incorrect recorded resolution", err)
		}
		m.PreviousQuality = "720p"
		if err := Import(t.Context(), downloads, library, m); err != nil || backup.VersionID() == "" || !backup.Matches(library) {
			t.Fatal("upgrade", err)
		}
		if err := SwapVersion(library, next, backup); err != nil || !Swapped(library, next, backup) || !old.Matches(library) {
			t.Fatal("rollback", err)
		}
		if err := SwapVersion(library, next, backup); err != ErrChanged {
			t.Fatal("stale rollback", err)
		}
		if err := os.Remove(filepath.Join(library, backup.Path)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(library, backup.Path), []byte("unrelated"), 0600); err != nil {
			t.Fatal(err)
		}
		next.Path = backup.Path
		if err := SwapVersion(library, old, next); err != ErrChanged || !old.Matches(library) {
			t.Fatal("foreign backup accepted")
		}
	}
}

func TestVideoTrackMetadata(t *testing.T) {
	const main = `{"codec_type":"video","codec_name":"hevc","width":1920,"height":800}`
	const cover = `{"codec_type":"video","width":1280,"height":720,"disposition":{"attached_pic":1}}`
	const tracks = `{"codec_type":"audio","codec_name":"aac","channels":6,"tags":{"language":"ENG"},"disposition":{"default":1}},
 {"codec_type":"audio","codec_name":"opus","channels":2,"tags":{"language":"not a language"}},
 {"codec_type":"subtitle","codec_name":"subrip","tags":{"language":"pt-BR"},"disposition":{"forced":1}}`
	info, err := parseVideo([]byte(`{"streams":[` + cover + "," + main + "," + tracks + "]}"))
	if err != nil || info.VideoCodec != "hevc" || info.Quality != "1080p" || len(info.Tracks) != 3 {
		t.Fatal(info, err)
	}
	review := info.CodecReview()
	if !review.EncodeVideo || review.CopyAudio != 1 || review.EncodeAudio != 1 || review.DropSubtitles != 1 {
		t.Fatal(review)
	}
	info.VideoCodec = "h264"
	if info.CodecReview().EncodeVideo {
		t.Fatal("would re-encode compatible video")
	}
	a, b, s := info.Tracks[0], info.Tracks[1], info.Tracks[2]
	if a.Language != "eng" || !a.Default || a.Channels != 6 || b.Language != "" || !s.Forced || s.Language != "pt-br" || s.Kind != "subtitle" {
		t.Fatal(info)
	}
	for _, streams := range []string{cover, main + "," + main, tracks, ""} {
		if _, err := parseVideo([]byte(`{"streams":[` + streams + "]}")); err != ErrQuality {
			t.Fatal("expected one video", streams)
		}
	}
}

func TestAdoptedUpgradeProtectsAudio(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " required")
		}
	}
	downloads, library := t.TempDir(), t.TempDir()
	// Use an empty audio signal to exercise the container metadata.
	create := func(name, size string, audio bool) int64 {
		t.Helper()
		path := filepath.Join(downloads, name)
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=" + size + ":rate=1"}
		if audio {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=r=8000:cl=stereo", "-c:a", "pcm_s16le", "-metadata:s:a:0", "language=spa")
		}
		args = append(args, "-t", "1", "-c:v", "mpeg4", "-threads", "1", path)
		if b, err := exec.CommandContext(t.Context(), "ffmpeg", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	var old, next, backup Receipt
	m := Movie{Title: "Film", Year: "2025", TMDBID: 10, Receipt: &old, Path: "film.mkv", Size: create("film.mkv", "1280x720", true)}
	run := func() error { return Import(t.Context(), downloads, library, m) }
	if err := run(); err != nil {
		t.Fatal(err)
	}
	info, err := Inspect(t.Context(), library, m)
	if err != nil || info.VideoCodec != "mpeg4" || len(info.Tracks) != 1 || info.Tracks[0].Language != "spa" || info.Tracks[0].Channels != 2 {
		t.Fatal(info, err)
	}
	m.Path, m.Size = "silent.mkv", create("silent.mkv", "1920x1080", false)
	m.Previous, m.Receipt, m.Backup, m.VerifiedQuality = &old, &next, &backup, "1080p"
	for _, shared := range []bool{false, true} {
		m.Shared = shared
		if err := run(); err != ErrAudio || !old.Matches(library) || backup.Path != "" || next.Path != "" {
			t.Fatal("lost audio", err)
		}
	}
	m.Shared = false
	m.Path, m.Size = "stereo.mkv", create("stereo.mkv", "1920x1080", true)
	m.RequiredAudioLanguages = "en"
	for _, shared := range []bool{true, false} {
		m.Shared = shared
		if err := run(); err != ErrAudioLanguage || !old.Matches(library) || backup.Path != "" || next.Path != "" {
			t.Fatal("accepted wrong audio language", err)
		}
	}
	m.RequiredAudioLanguages = ""
	originalPath, originalSize := m.Path, m.Size
	m.Path = "commentary.mkv"
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-i", filepath.Join(downloads, originalPath), "-c", "copy", "-disposition:a:0", "+comment", filepath.Join(downloads, m.Path))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	st, err := os.Stat(filepath.Join(downloads, m.Path))
	if err != nil {
		t.Fatal(err)
	}
	m.Size = st.Size()
	if err := run(); err != ErrAudio || !old.Matches(library) || backup.Path != "" || next.Path != "" {
		t.Fatal("accepted commentary-only upgrade", err)
	}
	m.Path, m.Size = originalPath, originalSize
	m.RequiredAudioLanguages = "es"
	if err := run(); err != nil || !next.Matches(library) || !backup.Matches(library) {
		t.Fatal("audio replacement failed", err)
	}
}

func TestAudioLanguageConversion(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " required")
		}
	}
	downloads := t.TempDir()
	path := filepath.Join(downloads, "movie.mkv")
	cmd := exec.CommandContext(t.Context(), "ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=1", "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo", "-map", "0:v", "-map", "1:a", "-map", "1:a", "-metadata:s:a:0", "language=eng", "-metadata:s:a:1", "language=jpn", "-map", "1:a", "-metadata:s:a:2", "language=fra", "-metadata:s:a:2", "title=Director Commentary", "-t", "1", "-threads", "1", "-c:v", "mpeg4", "-c:a", "pcm_s16le", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"hardlink", "copy", "convert", "selective"} {
		library := t.TempDir()
		var saved Receipt
		m := Movie{Title: "Film", Year: "2025", TMDBID: 10, Path: "movie.mkv", Size: info.Size(), Shared: mode == "hardlink", Transcode: mode == "convert" || mode == "selective", ReuseStreams: mode == "selective", Receipt: &saved, RequiredAudioLanguages: "en, fr"}
		if err := Import(t.Context(), downloads, library, m); err != ErrAudioLanguage || saved.Path != "" {
			t.Fatal(mode, err, saved)
		}
		m.RequiredAudioLanguages = "en, JA"
		if err := Import(t.Context(), downloads, library, m); err != nil || !saved.Matches(library) {
			t.Fatal(mode, err)
		}
		f, err := os.Open(filepath.Join(library, saved.Path))
		if err != nil {
			t.Fatal(err)
		}
		probe, err := probeStreams(t.Context(), f, videoFormats)
		f.Close()
		if err != nil || !hasAudioLanguages(probe.Streams, "eng,jpn") || len(probe.Streams) != 4 || !probe.Streams[3].commentary() || hasAudioLanguages(probe.Streams, "fr") {
			t.Fatal(mode, err)
		}
		if after, err := os.Stat(path); err != nil || !os.SameFile(info, after) || info.Size() != after.Size() {
			t.Fatal("changed original", mode)
		}
	}
}

func TestLinkedSeasonMovedBeforePublication(t *testing.T) {
	for _, shared := range []bool{true, false} {
		downloads, library := t.TempDir(), t.TempDir()
		m := Movie{Title: "Show", Year: "2024", TMDBID: 42, Season: 3, Episode: 2, Shared: shared, LinkedSeries: true, Path: "episode.mkv", Size: 6}
		src := filepath.Join(downloads, m.Path)
		if err := os.WriteFile(src, []byte("source"), 0600); err != nil {
			t.Fatal(err)
		}
		dir, name, err := m.PreviewName()
		if err != nil {
			t.Fatal(err)
		}
		season := filepath.Join(library, dir)
		if err := os.MkdirAll(season, 0700); err != nil {
			t.Fatal(err)
		}
		m.BeforePublish = func() bool {
			if err := os.Rename(season, season+".prior"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(season, 0700); err != nil {
				t.Fatal(err)
			}
			return true
		}
		if err := Import(t.Context(), downloads, library, m); err != ErrChanged {
			t.Fatal("moved season accepted", err)
		}
		for _, p := range []string{season, season + ".prior"} {
			if entries, err := os.ReadDir(p); err != nil || len(entries) != 0 {
				t.Fatal("published", name, entries, err)
			}
		}
		if data, err := os.ReadFile(src); err != nil || string(data) != "source" {
			t.Fatal("source changed")
		}
	}
}

func TestLinkedMovieExchangeFailure(t *testing.T) {
	for _, move := range []bool{false, true} {
		downloads, library := t.TempDir(), t.TempDir()
		m := Movie{Title: "Film", Year: "2020", TMDBID: 42, LinkedMovie: true, MovieFolderInode: new(uint64), Path: "film.mkv", Size: 3, Receipt: &Receipt{}, BeforePublish: func() bool { return true }}
		dir, name, err := m.PreviewName()
		if err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(library, dir)
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name+".mkv")
		source := filepath.Join(downloads, m.Path)
		if err := os.WriteFile(source, []byte("new"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(library, path), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(library, path))
		if err != nil {
			t.Fatal(err)
		}
		old := receipt(path, info)
		m.Previous = &old
		called := false
		m.PrepareExchange = func(current, next Receipt) bool {
			called = true
			if current != old || next.Path != old.Path || next.Inode == old.Inode {
				t.Fatal("incorrect exchange identities")
			}
			if move {
				if err := os.Rename(folder, folder+".prior"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(folder, 0700); err != nil {
					t.Fatal(err)
				}
				folder += ".prior"
			}
			return move
		}
		if err := Import(t.Context(), downloads, library, m); err != ErrChanged || !called {
			t.Fatal(err, called)
		}
		if entries, err := os.ReadDir(folder); err != nil || len(entries) != 1 {
			t.Fatal(entries, err)
		}
		for file, want := range map[string]string{source: "new", filepath.Join(folder, name+".mkv"): "old"} {
			if b, err := os.ReadFile(file); err != nil || string(b) != want {
				t.Fatal("changed file", file, err)
			}
		}
	}
}

func TestLooseMovieConflicts(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Movies")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.Mkdir(dir, 0700))
	stem := "Film (2024)"
	file := filepath.Join(dir, stem+".mkv")
	neighbor := filepath.Join(dir, "Film (2023).mkv")
	must(os.WriteFile(neighbor, []byte("other"), 0600))
	must(os.Symlink(neighbor, file))
	dst, err := os.OpenRoot(root)
	must(err)
	defer dst.Close()
	check := func(valid bool, wantErr error) {
		t.Helper()
		entry, err := looseEntry(dst, "Movies", stem)
		if err != wantErr || (entry != nil) != valid || valid && entry.Name() != stem+".mkv" {
			t.Fatal(entry, err)
		}
	}
	check(false, ErrSource)
	must(os.Remove(file))
	check(false, nil)
	must(os.WriteFile(file, []byte("video"), 0600))
	check(true, nil)
	must(os.WriteFile(filepath.Join(dir, stem+".mp4"), []byte("duplicate"), 0600))
	check(false, ErrSource)
}
