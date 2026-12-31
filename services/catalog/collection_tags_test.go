package catalog

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"github.com/flagon-io/cask/services/catalog/contract"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAlbumCollaborations(t *testing.T) {
	const a = "00000000-0000-4000-8000-0000000000aa"
	const b = "00000000-0000-4000-8000-0000000000bb"
	g := newCollectionGroup("music", "North/Album")
	for _, raw := range []string{a + "; " + b, b + "," + strings.ToUpper(a), b + "/" + a + "/" + a} {
		g.mergeTags(collectionTags{AlbumArtistID: albumArtists(raw)})
	}
	if g.State == "conflict" || g.Metadata.AlbumArtistID != "" || strings.Join(g.Metadata.AlbumArtistIDs, ";") != a+";"+b {
		t.Fatal(g.Metadata)
	}
	g.State = "complete"
	watches := contract.PublicationSettings{Watches: []contract.PublicationWatch{{Author: "A", AlbumArtistID: a}, {Author: "B", AlbumArtistID: b}}}
	for _, row := range publicationReport("music", watches, []contract.CollectionEntry{g.CollectionEntry}, time.Now()).Items {
		if row.Present != 1 {
			t.Fatal(row)
		}
	}
	g.mergeTags(collectionTags{AlbumArtistID: a})
	if g.State != "conflict" {
		t.Fatal("accepted changed album credits")
	}
	for _, bad := range []string{a + ";invalid", b + ",", strings.Repeat(a+";", 16) + b} {
		if albumArtists(bad) != "" {
			t.Fatal("partial credit", bad)
		}
	}
}

func TestComicInfoOrder(t *testing.T) {
	g := newCollectionGroup("comics", "Sky {comicvine-12} [issues-101-103]")
	add := func(name, number string) {
		f, err := os.CreateTemp(t.TempDir(), "*.cbz")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		z := zip.NewWriter(f)
		w, err := z.Create("ComicInfo.xml")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("<ComicInfo><Series>Sky</Series><Publisher>House</Publisher><Number>" + number + "</Number></ComicInfo>")); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		st, _ := f.Stat()
		tags := comicTags(f, st.Size())
		if tags.Unreadable || tags.Issue != number {
			t.Fatal(tags)
		}
		g.add("comics", name, "cbz", 1, false, false, tags)
	}
	add("Last", "103")
	add("First #0101", "101")
	add("Extra", "101.5")
	result := g.finish("comics")
	if result.Metadata.Publisher != "House" || result.State != "incomplete" || strings.Join(result.Gaps, ",") != "102" || strings.Join(result.ReadingOrder, ",") != "First #0101.cbz,Extra.cbz,Last.cbz" {
		t.Fatal(result)
	}
	add("Middle #102", "104")
	if g.State != "conflict" {
		t.Fatal("accepted disagreeing ComicInfo number")
	}
	g = newCollectionGroup("comics", "Sky [issues-0-1]")
	add("Prologue", "0")
	add("Pilot", "1")
	if g.finish("comics").State != "complete" {
		t.Fatal("lost issue zero")
	}
}

func tagBook(t *testing.T, target, doc string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for path, data := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="Contents/book.opf"/></rootfiles></container>`,
		"Contents/book.opf":      `<package xmlns:dc="http://purl.org/dc/elements/1.1/"><metadata><dc:title>Morning</dc:title><dc:creator>Lane</dc:creator><dc:language>en</dc:language>` + doc + `</metadata></package>`,
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFictionBookHeader(t *testing.T) {
	const doc = `<FictionBook xmlns="http://www.gribuser.ru/xml/fictionbook/2.0"><stylesheet/><description>
<title-info><book-title>Morning</book-title><author><first-name>Mo</first-name><last-name>Lane</last-name></author><author><nickname>Sky</nickname></author><lang>en</lang></title-info>
<publish-info><publisher>North</publisher><isbn>978-0-306-40615-7</isbn></publish-info></description><body><isbn>wrong</isbn></body></FictionBook>`
	read := func(s string) collectionTags { return fb2Tags(strings.NewReader(s)) }
	if got := read(doc); got.Title != "Morning" || got.Creator != "Mo Lane, Sky" || got.Language != "en" || got.Publisher != "North" || got.ProviderID != "isbn:9780306406157" || got.Conflict {
		t.Fatal(got)
	}
	for _, bad := range []string{"<!DOCTYPE FictionBook>" + doc, strings.Repeat(" ", 512<<10) + doc, "<FictionBook><body>" + doc, "<FictionBook><description>"} {
		if !read(bad).Unreadable {
			t.Fatal("invalid or oversized header accepted")
		}
	}
	if !read(strings.Replace(doc, "</publish-info>", "<isbn>9780131103627</isbn></publish-info>", 1)).Conflict {
		t.Fatal("conflicting editions accepted")
	}
}

func TestEmbeddedBookIdentityAndCache(t *testing.T) {
	root := t.TempDir()
	s := &Service{library: root, configPath: filepath.Join(t.TempDir(), "catalog.json")}
	ctx := t.Context()
	db, err := s.progressStore()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scan := func() contract.CollectionEntry {
		t.Helper()
		out, err := s.collection(ctx, "books", true)
		if err != nil || len(out.Items) != 1 || out.Items[0].Metadata == nil {
			t.Fatal(out, err)
		}
		return out.Items[0]
	}
	path := filepath.Join(root, "books", "Shelf", "volume.epub")
	tagBook(t, path, `<dc:identifier>urn:isbn:978-0-306-40615-7</dc:identifier>`)
	item := scan()
	if item.ProviderID != "isbn:9780306406157" || item.Title != "volume" || item.Creator != "Shelf" || item.Metadata.Title != "Morning" || item.Metadata.Creator != "Lane" || item.Metadata.Language != "en" {
		t.Fatal(item, item.Metadata)
	}
	report := publicationReport("books", contract.PublicationSettings{Watches: []contract.PublicationWatch{{Identifier: "9780306406157"}}}, []contract.CollectionEntry{item}, time.Now())
	if report.Items[0].Present != 1 {
		t.Fatal(report)
	}
	cache, err := loadCollectionTags(ctx, db, "books")
	if err != nil {
		t.Fatal(err)
	}
	cache.remaining = 0
	rows, err := scanWithTags(ctx, root, "books", cache)
	if err != nil || rows[0].ProviderID != item.ProviderID || rows[0].Metadata.Pending != 0 {
		t.Fatal(rows, err)
	}
	tagBook(t, path, `<dc:identifier>urn:isbn:9780306406150</dc:identifier>`)
	cache, err = loadCollectionTags(ctx, db, "books")
	if err != nil {
		t.Fatal(err)
	}
	cache.remaining = 0
	rows, err = scanWithTags(ctx, root, "books", cache)
	if err != nil || rows[0].ProviderID != "" || rows[0].Metadata.Pending != 1 {
		t.Fatal(rows, err)
	}
	if x := scan(); x.State != "conflict" || x.ProviderID != "" {
		t.Fatal(x)
	}
	if c, err := loadCollectionTags(ctx, db, "books"); err != nil || len(c.previous) != 1 {
		t.Fatal(c, err)
	}
	tagBook(t, path, strings.Repeat("x", 600<<10))
	if x := scan(); x.Metadata.Unreadable != 1 {
		t.Fatal(x)
	}
	if err := os.Rename(filepath.Join(root, "books"), filepath.Join(root, "offline")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.collection(ctx, "books", true); err == nil {
		t.Fatal("published offline scan")
	}
	if p, err := s.collection(ctx, "books", false); err != nil || len(p.Items) != 1 || p.Items[0].Metadata.Unreadable != 1 {
		t.Fatal(p, err)
	}
}

func TestAudioTagConflicts(t *testing.T) {
	var r audioReport
	if err := json.Unmarshal([]byte(`{"streams":[{"codec_type":"audio","codec_name":"aac"}],"format":{"duration":"8.0","tags":{"narrator":"June","language":"en"}},"chapters":[{"start_time":"0","end_time":"4"},{"start_time":"3","end_time":"8"}]}`), &r); err != nil {
		t.Fatal(err)
	}
	for _, period := range [][2]string{{"3", "8"}, {"5", "4"}, {"4", "9"}, {"NaN", "7"}} {
		r.Chapters[1].Start, r.Chapters[1].End = period[0], period[1]
		if tags := r.tags("audiobooks"); !tags.Conflict || tags.Chapters != 0 {
			t.Fatal(period, tags)
		}
	}
	r.Chapters[1].Start, r.Chapters[1].End = "4", "8"
	if tags := r.tags("audiobooks"); tags.Conflict || tags.Chapters != 2 || tags.Narrator != "June" || tags.Language != "en" {
		t.Fatal(tags)
	}
	const first = "00000000-0000-4000-8000-000000000001"
	g := newCollectionGroup("music", "Album {mbid-"+first+"}")
	g.add("music", "01", "flac", 1, false, false, collectionTags{Track: 1, Tracks: 1, ProviderID: "mbid:00000000-0000-4000-8000-000000000002"})
	if row := g.finish("music"); row.State != "conflict" || row.ProviderID != "mbid:"+first {
		t.Fatal(row)
	}
}

func TestEmbeddedAudioInventory(t *testing.T) {
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name)
		}
	}
	root := t.TempDir()
	s := &Service{library: root, configPath: filepath.Join(t.TempDir(), "catalog.json")}
	ctx := t.Context()
	db, err := s.progressStore()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	audio := func(path string, extra ...string) {
		t.Helper()
		dst := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			t.Fatal(err)
		}
		args := []string{"-nostdin", "-v", "error", "-f", "lavfi", "-i", "anullsrc=d=2:r=16000:cl=mono"}
		args = append(args, extra...)
		if out, err := exec.CommandContext(ctx, "ffmpeg", append(args, dst)...).CombinedOutput(); err != nil {
			t.Fatal(string(out), err)
		}
	}
	const id = "00000000-0000-4000-8000-000000000003"
	for title, n := range map[string]string{"First": "1/3", "Last": "3/3"} {
		audio("music/Artist/Record/"+title+".flac", "-metadata", "album=Skies", "-metadata", "album_artist=Artist", "-metadata", "track="+n, "-metadata", "MUSICBRAINZ_ALBUMID="+id, "-metadata", "MUSICBRAINZ_ALBUMARTISTID="+id, "-metadata", "MUSICBRAINZ_RELEASEGROUPID="+id)
	}
	out, err := s.collection(ctx, "music", true)
	if err != nil || len(out.Items) != 1 {
		t.Fatal(err, out)
	}
	item := out.Items[0]
	if item.State != "incomplete" || strings.Join(item.Gaps, ",") != "2" || item.ProviderID != "mbid:"+id || item.Metadata.Title != "Skies" || item.Metadata.AlbumArtistID != id || item.Metadata.ReleaseGroup != id || item.Metadata.Creator != "Artist" {
		t.Fatal(item, item.Metadata)
	}
	audio("music/Artist/Record/02.flac", "-metadata", "track=1/3")
	out, err = s.collection(ctx, "music", true)
	if err != nil || out.Items[0].State != "conflict" {
		t.Fatal(out, err)
	}
	meta := filepath.Join(root, "chapters")
	if err := os.WriteFile(meta, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=1000\ntitle=Here\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=1000\nEND=2000\ntitle=There\n"), 0600); err != nil {
		t.Fatal(err)
	}
	audio("audiobooks/Author/Sun [chapters-2]/Story.m4b", "-i", meta, "-map_metadata", "1", "-map_chapters", "1", "-metadata", "album=Sun", "-c:a", "aac", "-f", "mp4")
	out, err = s.collection(ctx, "audiobooks", true)
	if err != nil || len(out.Items) != 1 {
		t.Fatal(err, out)
	}
	item = out.Items[0]
	if item.State != "complete" || item.Metadata.Chapters != 2 || strings.Join(item.Metadata.ChapterTitles, ",") != "Here,There" {
		t.Fatal(item, item.Metadata)
	}
}
