package processing

import (
	"strconv"
	"strings"
)

// Copy every embedded subtitle or fail the job. Explicit dispositions stop
// FFmpeg from enabling a non-default track just because it is first.
func subtitleArgs(streams []probeStream) []string {
	args := []string{"-map", "0:s?", "-c:s", "copy"}
	n := 0
	for _, s := range streams {
		if s.Type != "subtitle" {
			continue
		}
		var flags []string
		if s.Disposition.Default != 0 {
			flags = append(flags, "default")
		}
		if s.Disposition.Forced != 0 {
			flags = append(flags, "forced")
		}
		if len(flags) == 0 {
			flags = []string{"0"}
		}
		args = append(args, "-disposition:s:"+strconv.Itoa(n), strings.Join(flags, "+"))
		if lang := strings.ToLower(s.Tags.Language); languageTag.MatchString(lang) {
			args = append(args, "-metadata:s:s:"+strconv.Itoa(n), "language="+lang)
		}
		n++
	}
	return args
}

func sameSubtitles(source, output []probeStream) bool {
	type track struct {
		codec, language      string
		defaultTrack, forced int
	}
	tracks := func(streams []probeStream) []track {
		var list []track
		for _, s := range streams {
			if s.Type != "subtitle" {
				continue
			}
			lang := strings.ToLower(s.Tags.Language)
			if lang == "und" {
				lang = ""
			}
			list = append(list, track{s.Codec, lang, s.Disposition.Default, s.Disposition.Forced})
		}
		return list
	}
	a, b := tracks(source), tracks(output)
	if len(a) != len(b) {
		return false
	}
	for i, t := range a {
		if t.codec == "" || t.codec == "unknown" || t != b[i] {
			return false
		}
	}
	return true
}
