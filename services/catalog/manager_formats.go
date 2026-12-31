package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/catalog/contract"
)

type managerScore struct {
	Format int
	Name   string
	Score  int
}

type managerFormat struct {
	ID             int
	Name           string
	Specifications []struct {
		Implementation string
		Negate         bool
		Required       bool
		Fields         []managerField
	}
}

// Fetch once per connection, never per profile. A missing or slow optional
// endpoint must leave the existing quality order usable.
func (s *Service) managerFormats(ctx context.Context, src SourceConfig, profiles []managerQuality) map[int]managerFormat {
	needed := false
	for _, p := range profiles {
		for _, v := range p.FormatItems {
			if v.Score != 0 {
				needed = true
				break
			}
		}
		if needed {
			break
		}
	}
	if !needed {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	var formats []managerFormat
	code, err := s.arrJSON(ctx, src, http.MethodGet, "customformat", nil, nil, &formats)
	if err != nil || code != http.StatusOK || len(formats) > 1024 || formats == nil {
		return nil
	}
	definitions := make(map[int]managerFormat, len(formats))
	for _, v := range formats {
		if v.ID <= 0 {
			continue
		}
		if _, exists := definitions[v.ID]; exists {
			definitions[v.ID] = managerFormat{}
			continue
		}
		definitions[v.ID] = v
	}
	return definitions
}

func (p managerQuality) previewFormats(order *contract.ManagerQualityOrder, definitions map[int]managerFormat, manager, secret string) {
	order.MinimumScore = p.MinFormatScore
	order.UpgradeGain = p.MinUpgradeFormatScore
	order.UpgradeScore = p.CutoffFormatScore
	ids, names := map[int]int{}, map[string]int{}
	for _, v := range p.FormatItems {
		if v.Score != 0 {
			ids[v.Format]++
			names[strings.ToLower(strings.TrimSpace(v.Name))]++
		}
	}
	for _, v := range p.FormatItems {
		if v.Score == 0 {
			continue
		}
		if len(order.Formats) >= acquisition.MaxFormats {
			order.FormatsOmitted++
			continue
		}
		name := strings.TrimSpace(v.Name)
		result := contract.ManagerFormat{Name: name, Points: v.Score}
		definition := definitions[v.Format]
		switch {
		case name == "" || utf8.RuneCountInString(name) > 128 || strings.IndexFunc(name, unicode.IsControl) >= 0 || secret != "" && strings.Contains(name, secret):
			result.Name = "Unnamed format"
			result.Issue = "identity"
		case definitions == nil:
			result.Issue = "unavailable"
		case ids[v.Format] != 1 || names[strings.ToLower(name)] != 1 || definition.ID <= 0 || strings.TrimSpace(definition.Name) != name || utf8.RuneCountInString(name) > 32:
			result.Issue = "identity"
		case v.Score < -acquisition.MaxWeight || v.Score > acquisition.MaxWeight:
			result.Issue = "score"
		default:
			result.Pattern, result.Conditions, result.Issue = definition.releaseRule(manager, secret)
		}
		order.Formats = append(order.Formats, result)
	}
}

// The managers use different numeric QualitySource enums. Only map
// sources distinguishable by Cask's normalized release labels.
func managerSource(manager string, id int) string {
	switch manager {
	case "radarr":
		return map[int]string{6: "HDTV", 7: "WEBDL", 8: "WEBRip", 9: "Bluray"}[id]
	case "sonarr":
		return map[int]string{1: "HDTV", 3: "WEBDL", 4: "WEBRip", 6: "Bluray"}[id]
	}
	return ""
}

// Keep a single score and preserve every group. If any condition cannot
// be evaluated, withhold the entire rule and all upstream values.
func (f managerFormat) releaseRule(manager, secret string) (string, []acquisition.FormatCondition, string) {
	if len(f.Specifications) == 0 || len(f.Specifications) > 32 {
		return "", nil, "unsupported"
	}
	var conditions []acquisition.FormatCondition
	var titles []string
	var required []string
	simple := true
	for _, s := range f.Specifications {
		c := acquisition.FormatCondition{Negate: s.Negate, Required: s.Required}
		if s.Implementation == "LanguageSpecification" {
			if !languageCondition(manager, s.Fields, &c) {
				return "", nil, "unsupported"
			}
			simple = false
			conditions = append(conditions, c)
			continue
		}
		if s.Implementation == "SizeSpecification" {
			var minGiB, maxGiB *float64
			for _, field := range s.Fields {
				switch field.Name {
				case "min":
					if json.Unmarshal(field.Value, &minGiB) != nil {
						return "", nil, "unsupported"
					}
				case "max":
					if json.Unmarshal(field.Value, &maxGiB) != nil {
						return "", nil, "unsupported"
					}
				}
			}
			if len(s.Fields) != 2 || minGiB == nil || maxGiB == nil {
				return "", nil, "unsupported"
			}
			c.Kind = "size"
			c.Size = &acquisition.FormatSize{MinGiB: *minGiB, MaxGiB: *maxGiB}
			if !c.Valid() {
				return "", nil, "unsupported"
			}
			simple = false
			conditions = append(conditions, c)
			continue
		}
		if len(s.Fields) != 1 || s.Fields[0].Name != "value" {
			return "", nil, "unsupported"
		}
		raw := s.Fields[0].Value
		switch s.Implementation {
		case "ReleaseTitleSpecification", "ReleaseGroupSpecification":
			c.Kind = "title"
			if s.Implementation == "ReleaseGroupSpecification" {
				c.Kind = "release_group"
				simple = false
			}
			if json.Unmarshal(raw, &c.Value) != nil || secret != "" && strings.Contains(c.Value, secret) || !c.Valid() {
				return "", nil, "expression"
			}
			if c.Kind == "release_group" {
				break
			}
			simple = simple && !c.Negate
			titles = append(titles, c.Value)
			if c.Required {
				required = append(required, c.Value)
			}
		case "ResolutionSpecification", "SourceSpecification":
			simple = false
			var n int
			if json.Unmarshal(raw, &n) != nil {
				return "", nil, "unsupported"
			}
			if s.Implementation == "ResolutionSpecification" {
				c.Kind, c.Value = "resolution", strconv.Itoa(n)+"p"
			} else {
				c.Kind, c.Value = "source", managerSource(manager, n)
			}
			if !c.Valid() {
				return "", nil, "unsupported"
			}
		default:
			return "", nil, "unsupported"
		}
		conditions = append(conditions, c)
	}
	// Continue returning the original pattern shape for simple profiles.
	if simple && len(required) <= 1 {
		pattern := titles[0]
		if len(required) == 1 {
			pattern = required[0]
		} else if len(titles) > 1 {
			pattern = "(?:" + strings.Join(titles, ")|(?:") + ")"
		}
		if (acquisition.FormatRule{Regex: true, Labels: pattern}).Pattern() != nil {
			return pattern, nil, ""
		}
	}
	if len(conditions) > 16 {
		return "", nil, "unsupported"
	}
	return "", conditions, ""
}
