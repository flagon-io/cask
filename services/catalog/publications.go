package catalog

import (
	"path/filepath"
	"regexp"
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

func validWatches(kind string, settings contract.PublicationSettings) bool {
	if kind != "books" && kind != "magazines" || settings.Revision < 0 || settings.Watches == nil || len(settings.Watches) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, w := range settings.Watches {
		for _, s := range []string{w.Author, w.Title} {
			if utf8.RuneCountInString(s) > 160 || strings.TrimSpace(s) != s || strings.IndexFunc(s, unicode.IsControl) >= 0 {
				return false
			}
		}
		if len(w.Identifier) > 24 {
			return false
		}
		id := publicationID(w.Identifier)
		date, err := time.Parse(time.DateOnly, w.FirstDate)
		dated := err == nil && date.Year() >= 1900 && date.Year() <= 9998
		if kind == "magazines" {
			if !validISSN(id) || w.Title == "" || w.Author != "" || !dated || w.FirstIssue < 1 || w.FirstIssue > 99999 {
				return false
			}
			switch w.Frequency {
			case "weekly", "monthly", "quarterly", "yearly":
			default:
				return false
			}
		} else {
			if w.Author == "" || w.FirstIssue != 0 || w.Frequency != "" {
				return false
			}
			if w.Identifier == "" {
				if w.Title != "" || w.FirstDate != "" {
					return false
				}
				id = "author:" + strings.ToLower(w.Author)
			} else if !validISBN(id) || !dated || w.Title == "" {
				return false
			}
		}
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

func publicationReport(settings contract.PublicationSettings, items []contract.CollectionEntry, now time.Time) *contract.PublicationReport {
	report := &contract.PublicationReport{Revision: settings.Revision, Items: []contract.PublicationStatus{}}
	ids := map[string]string{}
	authors := map[string][2]int{}
	for _, item := range items {
		if item.ProviderID != "" {
			ids[item.ProviderID] = item.State
		}
		author := strings.ToLower(item.Creator)
		counts := authors[author]
		if item.State == "complete" {
			counts[0]++
		} else {
			counts[1]++
		}
		authors[author] = counts
	}
	for _, w := range settings.Watches {
		status := contract.PublicationStatus{Watch: w}
		id := publicationID(w.Identifier)
		first, _ := time.Parse(time.DateOnly, w.FirstDate)
		switch {
		case id == "":
			counts := authors[strings.ToLower(w.Author)]
			status.Present, status.Conflicts = counts[0], counts[1]
		case w.FirstIssue == 0:
			switch ids["isbn:"+id] {
			case "complete":
				status.Present++
			case "":
				if first.After(now) {
					status.NextDate = w.FirstDate
				} else {
					status.Missing++
				}
			default:
				status.Conflicts++
			}
		default:
			for n := w.FirstIssue; n <= 99999; n++ {
				date := issueDate(first, w.Frequency, n-w.FirstIssue)
				if date.After(now) {
					status.NextDate = date.Format(time.DateOnly)
					status.NextIssue = n
					break
				}
				number := strconv.Itoa(n)
				switch ids["issn:"+id+"#"+number] {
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
