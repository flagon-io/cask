package catalog

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/catalog/contract"
)

var serialLabel = regexp.MustCompile(`(?i)^(.+?)\s*\{issn-([0-9]{4}-?[0-9]{3}[0-9x])\}$`)
var serialIssue = regexp.MustCompile(`(?:^|[ _-])#([0-9]{1,5})(?:$|[ _-])`)

func validISSN(id string) bool {
	if len(id) != 8 || id == "00000000" {
		return false
	}
	sum := 0
	for i, c := range id {
		n := int(c - '0')
		if i == 7 && c == 'x' {
			n = 10
		} else if n < 0 || n > 9 {
			return false
		}
		sum += n * (8 - i)
	}
	return sum%11 == 0
}

func publicationID(id string) string { return strings.ToLower(strings.ReplaceAll(id, "-", "")) }

func magazineIssue(folder, stem string) *collectionGroup {
	g := &collectionGroup{}
	g.State = "conflict"
	g.Title = stem
	label := serialLabel.FindStringSubmatch(filepath.Base(folder))
	matches := serialIssue.FindStringSubmatch(stem)
	if label == nil || matches == nil || strings.Count(stem, "#") != 1 {
		return g
	}
	id := publicationID(label[2])
	number, _ := strconv.Atoi(matches[1])
	if number == 0 || !validISSN(id) {
		return g
	}
	g.State = ""
	g.Title = strings.TrimSpace(label[1]) + " #" + strconv.Itoa(number)
	g.ProviderID = "issn:" + id + "#" + strconv.Itoa(number)
	return g
}

var watchedShelves = []string{"books", "audiobooks", "music", "comics", "magazines"}

func watchable(kind string) bool { return slices.Contains(watchedShelves, kind) }

func watchKey(kind string, w contract.PublicationWatch) string {
	if kind == "music" && w.AlbumArtistID != "" {
		return "artist:" + strings.ToLower(w.AlbumArtistID)
	}
	if w.Identifier == "" {
		return "creator:" + strings.ToLower(w.Author)
	}
	switch kind {
	case "music":
		if w.ReleaseGroup {
			return "group:" + strings.ToLower(w.Identifier)
		}
		return "mbid:" + strings.ToLower(w.Identifier)
	case "comics":
		return "comicvine:" + w.Identifier
	case "magazines":
		return "issn:" + publicationID(w.Identifier)
	default:
		return "isbn:" + publicationID(w.Identifier)
	}
}

func validWatches(kind string, settings contract.PublicationSettings) bool {
	if !watchable(kind) || settings.Revision < 0 || settings.Watches == nil || len(settings.Watches) > 100 {
		return false
	}
	remainingDates := 1000
	seen := map[string]bool{}
	for _, w := range settings.Watches {
		for _, s := range []string{w.Author, w.Title} {
			if utf8.RuneCountInString(s) > 160 || strings.TrimSpace(s) != s || strings.IndexFunc(s, unicode.IsControl) >= 0 {
				return false
			}
		}
		if w.AlbumArtistID != "" && (kind != "music" || w.Identifier != "" || !releaseUUID.MatchString(w.AlbumArtistID)) {
			return false
		}
		if len(w.Identifier) > 36 || kind != "music" && (len(w.Identifier) > 24 || w.RequireLossless || w.ReleaseGroup) {
			return false
		}
		id := publicationID(w.Identifier)
		date, err := time.Parse(time.DateOnly, w.FirstDate)
		dated := err == nil && date.Year() >= 1900 && date.Year() <= 9998
		if len(w.FollowingIssues) > 0 && (kind != "magazines" || w.Frequency != "calendar") {
			return false
		}
		if kind == "magazines" {
			if !validISSN(id) || w.Title == "" || w.Author != "" || !dated || w.FirstIssue < 1 || w.FirstIssue > 99999 {
				return false
			}
			switch w.Frequency {
			case "weekly", "monthly", "quarterly", "yearly":
			case "calendar":
				remainingDates -= len(w.FollowingIssues)
				if len(w.FollowingIssues) > 100 || remainingDates < 0 {
					return false
				}
				last := w.FirstIssue
				for _, issue := range w.FollowingIssues {
					next, err := time.Parse(time.DateOnly, issue.Date)
					if err != nil || next.Year() > 9998 || next.Before(date) || issue.Number <= last || issue.Number > 99999 {
						return false
					}
					last, date = issue.Number, next
				}
			default:
				return false
			}
		} else {
			if w.Author == "" || w.FirstIssue != 0 || w.Frequency != "" {
				return false
			}
			if w.Identifier == "" {
				if w.Title != "" || w.FirstDate != "" || w.ReleaseGroup {
					return false
				}
			} else {
				if !dated || w.Title == "" {
					return false
				}
				switch kind {
				case "music":
					if !releaseUUID.MatchString(w.Identifier) {
						return false
					}
				case "comics":
					n, err := strconv.Atoi(w.Identifier)
					if err != nil || n <= 0 || strconv.Itoa(n) != w.Identifier {
						return false
					}
				default:
					if !validISBN(id) {
						return false
					}
				}
			}
		}
		id = watchKey(kind, w)
		if seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Clamp to the last day of a shorter month without shifting subsequent issues.
func issueDate(first time.Time, frequency string, index int) time.Time {
	if frequency == "weekly" {
		return first.AddDate(0, 0, 7*index)
	}
	step := 1
	switch frequency {
	case "quarterly":
		step = 3
	case "yearly":
		step = 12
	}
	month := time.Date(first.Year(), first.Month()+time.Month(step*index), 1, 0, 0, 0, 0, time.UTC)
	last := month.AddDate(0, 1, -1).Day()
	return month.AddDate(0, 0, min(last, first.Day())-1)
}

// A manually supplied calendar ends with its last known issue. Never
// infer gaps between non-consecutive numbers or extrapolate future dates.
func scheduledIssue(w contract.PublicationWatch, first time.Time, i int) (int, time.Time) {
	if i == 0 {
		return w.FirstIssue, first
	}
	if w.Frequency != "calendar" {
		return w.FirstIssue + i, issueDate(first, w.Frequency, i)
	}
	if i > len(w.FollowingIssues) {
		return 0, time.Time{}
	}
	issue := w.FollowingIssues[i-1]
	date, _ := time.Parse(time.DateOnly, issue.Date)
	return issue.Number, date
}

func publicationReport(kind string, settings contract.PublicationSettings, items []contract.CollectionEntry, now time.Time) *contract.PublicationReport {
	report := &contract.PublicationReport{Revision: settings.Revision, Items: []contract.PublicationStatus{}}
	index := map[string][]*contract.CollectionEntry{}
	add := func(id string, item *contract.CollectionEntry) { index[id] = append(index[id], item) }
	for i := range items {
		item := &items[i]
		if item.ProviderID != "" {
			add(item.ProviderID, item)
		}
		add("creator:"+strings.ToLower(item.Creator), item)
		if (kind == "books" || kind == "audiobooks") && item.Metadata != nil {
			creator := item.Metadata.Creator
			if creator != "" && !strings.EqualFold(creator, item.Creator) {
				add("creator:"+strings.ToLower(creator), item)
			}
		}
		if kind == "music" && item.Metadata != nil {
			m := item.Metadata
			for _, artist := range m.AlbumArtistIDs {
				add("artist:"+artist, item)
			}
			if m.AlbumArtistID != "" {
				add("artist:"+m.AlbumArtistID, item)
			}
			if m.ReleaseGroup != "" {
				add("group:"+m.ReleaseGroup, item)
			}
			if m.Creator != "" && !strings.EqualFold(m.Creator, item.Creator) {
				add("creator:"+strings.ToLower(m.Creator), item)
			}
		}
	}
	for _, w := range settings.Watches {
		status := contract.PublicationStatus{Watch: w}
		key := watchKey(kind, w)
		first, _ := time.Parse(time.DateOnly, w.FirstDate)
		if w.FirstIssue == 0 {
			matches := index[key]
			for _, item := range matches {
				statusForItem(&status, item)
			}
			if w.ReleaseGroup && len(matches) > 1 {
				// One complete, qualifying edition satisfies the group.
				status.Gaps = nil
				switch {
				case status.Present > 0:
					status = contract.PublicationStatus{Watch: w, Present: 1}
				case status.Lossy > 0:
					status = contract.PublicationStatus{Watch: w, Lossy: 1}
				case status.Incomplete > 0:
					status = contract.PublicationStatus{Watch: w, Incomplete: 1}
				default:
					status.Conflicts = 1
				}
			}
			if w.Identifier != "" && len(matches) == 0 {
				if first.After(now) {
					status.NextDate = w.FirstDate
				} else {
					status.Missing = 1
				}
			}
		} else {
			for i := 0; i <= 99999-w.FirstIssue; i++ {
				n, date := scheduledIssue(w, first, i)
				if n == 0 {
					break
				}
				if date.After(now) {
					status.NextDate = date.Format(time.DateOnly)
					status.NextIssue = n
					break
				}
				number := strconv.Itoa(n)
				state := ""
				if found := index[key+"#"+number]; len(found) > 0 {
					state = found[0].State
				}
				switch state {
				case "complete":
					status.Present++
				case "":
					status.Missing++
					if len(status.Gaps) < 12 {
						status.Gaps = append(status.Gaps, "#"+number)
					}
				default:
					status.Conflicts++
				}
			}
		}
		report.Items = append(report.Items, status)
	}
	return report
}

func statusForItem(status *contract.PublicationStatus, item *contract.CollectionEntry) {
	switch item.State {
	case "incomplete":
		status.Incomplete++
		if status.Watch.Identifier != "" {
			status.Gaps = item.Gaps[:min(len(item.Gaps), 12)]
		}
	case "complete":
		if !status.Watch.RequireLossless {
			status.Present++
			return
		}
		m := item.Metadata
		if m == nil || m.Unreadable > 0 || m.Pending > 0 || len(m.Codecs) == 0 {
			status.Conflicts++
			return
		}
		lossy := false
		for _, codec := range m.Codecs {
			switch codec {
			case "flac", "alac", "pcm_s16le", "pcm_s24le", "pcm_s32le", "pcm_s16be", "pcm_s24be", "pcm_s32be", "pcm_f32le", "pcm_f64le":
			case "mp3", "aac", "opus", "vorbis", "mp2":
				lossy = true
			default:
				status.Conflicts++
				return
			}
		}
		if lossy {
			status.Lossy++
		} else {
			status.Present++
		}
	default:
		status.Conflicts++
	}
}
