package discovery

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
)

type monitorFilter struct{ kind, status, query, tag string }

func (f monitorFilter) valid() bool {
	return (f.tag == "" || f.tag == "-" || tagName.MatchString(f.tag)) && (f.kind == "" || validKind(f.kind)) && slices.Contains([]string{"", "skipped", "searching", "upcoming", "active", "import_failed", "stalled", "client_unavailable", "space_hold", "submitted", "available", "attention", "paused", "manager_paused", "missing", "changed", "inaccessible", "stream_issues", "video_conversion", "audio_conversion", "embedded_subtitles"}, f.status) &&
		utf8.ValidString(f.query) && utf8.RuneCountInString(f.query) <= 120 && !strings.ContainsAny(f.query, "\x00\r\n")
}

func (f monitorFilter) matchesStatus(status string, j fulfillmentJob) bool {
	switch f.status {
	case "paused", "manager_paused":
		return j.Display.Status == "cancelled"
	case "skipped":
		return len(j.Excluded) > 0
	case "import_failed":
		return j.Display.Status == "import_failed"
	case "stalled":
		return j.stalled()
	case "client_unavailable":
		return j.Display.Status == "waiting" && j.PollErrors > 0
	case "space_hold":
		return j.SpaceHold
	case "missing", "changed":
		return j.fileHealth() == f.status
	case "video_conversion", "audio_conversion", "embedded_subtitles":
		matches := func(review contract.CodecReview) bool {
			return f.status == "video_conversion" && review.EncodeVideo || f.status == "audio_conversion" && review.EncodeAudio > 0 || f.status == "embedded_subtitles" && review.DropSubtitles > 0
		}
		if j.MovieSet != nil && j.Display.Status == "imported" {
			return slices.ContainsFunc(j.DiscChecks, func(v contract.VideoInspection) bool { return v.Health == "verified" && matches(v.Review) })
		}
		return j.checkableFile() && j.Published.Health == "verified" && matches(j.Published.Review)
	case "stream_issues":
		if j.MovieSet != nil && j.Display.Status == "imported" {
			return slices.ContainsFunc(j.DiscChecks, streamIssue)
		}
		return j.checkableFile() && j.fileProblem() && j.Published.Health == "verified"
	case "inaccessible":
		return j.fileHealth() == "unavailable"
	default:
		return f.status == "" || status == f.status
	}
}

func (j fulfillmentJob) monitorState(m contract.Media, now time.Time) string {
	if j.SpaceHold || j.fileProblem() || j.stalled() || j.Display.Status == "waiting" && j.PollErrors >= 5 {
		return "attention"
	}
	if j.Display.Status == "monitoring" && (m.AirTime != nil || m.TVMazeID > 0) {
		if !released(m, now) {
			return "upcoming"
		}
		return "searching"
	}
	return monitorStatus(m.ReleaseDate, j.Display.Status, now.UTC().Format(time.DateOnly))
}

func monitorStatus(date, status, today string) string {
	switch status {
	case "monitoring":
		if date == "" || date > today {
			return "upcoming"
		}
		return "searching"
	case "available", "imported":
		return "available"
	case "blocked", "needs_review", "import_failed":
		return "attention"
	case "cancelled":
		return "paused"
	case "submitted":
		return "submitted"
	default:
		return "active"
	}
}

var episodeCode = regexp.MustCompile(`^(?:s([0-9]{1,3})e([0-9]{1,4})|([0-9]{1,3})x([0-9]{1,4}))$`)

func monitorTerms(raw string) []string {
	return strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

type episodeNumber struct{ season, episode int }

type monitorSearch struct {
	words    []string
	episodes []episodeNumber
}

// Parse only once per request, before acquiring the state lock.
func parseMonitorSearch(raw string) monitorSearch {
	var search monitorSearch
	for _, term := range monitorTerms(raw) {
		if code := episodeCode.FindStringSubmatch(term); code != nil {
			season, _ := strconv.Atoi(code[1] + code[3])
			episode, _ := strconv.Atoi(code[2] + code[4])
			search.episodes = append(search.episodes, episodeNumber{season, episode})
		} else {
			search.words = append(search.words, term)
		}
	}
	return search
}

// Episode codes match the canonical numbers, never a substring of a title.
func (q monitorSearch) matches(m monitorRecord, quality string) bool {
	for _, code := range q.episodes {
		if m.Media.Kind != "series" || code.season != m.Media.SeasonNumber || code.episode < m.Media.EpisodeNumber || code.episode > max(m.Media.EpisodeNumber, m.Media.EpisodeEnd) {
			return false
		}
	}
	if len(q.words) == 0 {
		return true
	}
	text := strings.Join(monitorTerms(m.Media.Title+" "+m.Media.SearchTitle+" "+m.EpisodeName+" "+m.Media.Year+" "+quality), " ")
	for _, term := range q.words {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}
