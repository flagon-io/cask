package catalog

import (
	"crypto/sha256"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/catalog/contract"
)

const maxSubtitle = 512 << 10

var subtitleSuffix = regexp.MustCompile(`^(?:\.([a-z]{2,3}(?:-[a-z]{2})?))?(?:\.(forced|sdh|cc))?\.(srt|vtt)$`)

// Exact sibling names take precedence over a unique release-tagged name.
// Resolve again for every read. Never interpret a client-supplied path.
func (v *localVideo) subtitles(library, selected string) ([]contract.PlaybackSubtitle, string) {
	root, err := os.OpenRoot(library)
	if err != nil {
		return nil, ""
	}
	defer root.Close()
	dir, err := root.OpenRoot(filepath.Dir(v.path))
	if err != nil {
		return nil, ""
	}
	defer dir.Close()
	folder, err := dir.Open(".")
	if err != nil {
		return nil, ""
	}
	defer folder.Close()
	video, err := dir.Lstat(filepath.Base(v.path))
	if err != nil || !os.SameFile(video, v.info) {
		return nil, ""
	}
	prefix := strings.TrimSuffix(filepath.Base(v.path), filepath.Ext(v.path))
	names, err := folder.Readdirnames(8193)
	if (err != nil && err != io.EOF) || len(names) > 8192 {
		return nil, ""
	}
	slices.Sort(names)
	// An empty list is a complete scan. Nil signals that coverage is unknown.
	tracks := []contract.PlaybackSubtitle{}
	exact := map[[2]string]bool{}
	for _, stem := range []string{prefix, v.taggedSubtitleStem(names, prefix)} {
		if stem == "" {
			continue
		}
		tagged := stem != prefix
		for _, name := range names {
			suffix, ok := strings.CutPrefix(name, stem)
			if !ok || len(suffix) > 24 {
				continue
			}
			parts := subtitleSuffix.FindStringSubmatch(strings.ToLower(suffix))
			if parts == nil {
				continue
			}
			info, err := dir.Lstat(name)
			if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > maxSubtitle {
				continue
			}
			lang, variant := parts[1], parts[2]
			if variant == "" && (lang == "sdh" || lang == "cc") {
				lang, variant = "", lang
			}
			if lang == "" {
				lang = "und"
			}
			key := [2]string{medianame.NormalizeLanguage(lang), variant}
			if tagged && exact[key] {
				continue
			}
			if !tagged {
				exact[key] = true
			}
			id := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d:%d", v.track.ID, name, info.Size(), info.ModTime().UnixNano()))))
			tracks = append(tracks, contract.PlaybackSubtitle{ID: id, ReleaseTagged: tagged, Language: lang, Variant: variant, Format: parts[3]})
			if id == selected {
				file, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
				if err != nil {
					return nil, ""
				}
				defer file.Close()
				st, err := file.Stat()
				if err != nil || !os.SameFile(st, info) || !st.Mode().IsRegular() || !st.ModTime().Equal(info.ModTime()) {
					return nil, ""
				}
				data, err := io.ReadAll(io.LimitReader(file, maxSubtitle+1))
				if err != nil || int64(len(data)) != info.Size() {
					return nil, ""
				}
				return nil, subtitleVTT(string(data))
			}
			if len(tracks) == 16 {
				return tracks, ""
			}
		}
	}
	return tracks, ""
}

var cueTiming = regexp.MustCompile(`^((?:[0-9]{2,3}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})[ \t]+-->[ \t]+((?:[0-9]{2,3}:)?[0-5][0-9]:[0-5][0-9][.,][0-9]{3})(?:[ \t].*)?$`)
var cueTag = regexp.MustCompile(`<[^<>\n]{1,128}>`)

// Emit only timed plain-text cues. Never forward styles, metadata, tags
// or arbitrary file bytes to the browser.
func subtitleVTT(raw string) string {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) || len(raw) > maxSubtitle {
		return ""
	}
	raw = strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(raw, "\ufeff"), "\r\n", "\n"), "\r", "\n")
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	cues := 0
	for block := range strings.SplitSeq(raw, "\n\n") {
		block = strings.TrimSpace(block)
		first, body, ok := strings.Cut(block, "\n")
		if !ok || first == "STYLE" || first == "REGION" || first == "NOTE" || strings.HasPrefix(first, "NOTE ") {
			continue
		}
		if !strings.Contains(first, "-->") {
			first, body, _ = strings.Cut(body, "\n")
		}
		m := cueTiming.FindStringSubmatch(strings.TrimSpace(first))
		if m == nil || len(body) > 8192 {
			continue
		}
		stamp := func(s string) string {
			if strings.Count(s, ":") == 1 {
				s = "00:" + s
			}
			return strings.Replace(s, ",", ".", 1)
		}
		start, end := stamp(m[1]), stamp(m[2])
		if len(end) < len(start) || len(end) == len(start) && end <= start {
			continue
		}
		body = strings.TrimSpace(cueTag.ReplaceAllString(body, ""))
		if body == "" {
			continue
		}
		out.WriteString(start + " --> " + end + "\n")
		for line := range strings.SplitSeq(body, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				out.WriteString(html.EscapeString(html.UnescapeString(line)) + "\n")
			}
		}
		out.WriteByte('\n')
		cues++
		if out.Len() > maxSubtitle || cues > 10000 {
			return ""
		}
	}
	if cues == 0 {
		return ""
	}
	return out.String()
}
