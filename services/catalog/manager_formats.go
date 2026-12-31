package catalog

import (
	"context"
	"encoding/json"
	"net/http"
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
		Fields         []struct {
			Name  string
			Value json.RawMessage
		}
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

func (p managerQuality) previewFormats(order *contract.ManagerQualityOrder, definitions map[int]managerFormat, secret string) {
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
		if len(order.Formats) >= 64 {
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
		case v.Score < -1000 || v.Score > 1000:
			result.Issue = "score"
		default:
			result.Pattern, result.Issue = definition.releasePattern(secret)
		}
		order.Formats = append(order.Formats, result)
	}
}

// A single type of optional specifications matches if any is true. A
// required match alone satisfies that group. Never drop an unsupported
// constraint or split a single score into independently scoring rules.
func (f managerFormat) releasePattern(secret string) (string, string) {
	if len(f.Specifications) == 0 || len(f.Specifications) > 32 {
		return "", "unsupported"
	}
	var required string
	var choices []string
	for _, s := range f.Specifications {
		if s.Implementation != "ReleaseTitleSpecification" || s.Negate || len(s.Fields) != 1 || s.Fields[0].Name != "value" || s.Required && required != "" {
			return "", "unsupported"
		}
		var value string
		if json.Unmarshal(s.Fields[0].Value, &value) != nil || secret != "" && strings.Contains(value, secret) || (acquisition.FormatRule{Regex: true, Labels: value}).Pattern() == nil {
			return "", "expression"
		}
		if s.Required {
			required = value
		}
		choices = append(choices, value)
	}
	pattern := required
	if pattern == "" {
		pattern = choices[0]
		if len(choices) > 1 {
			pattern = "(?:" + strings.Join(choices, ")|(?:") + ")"
		}
	}
	if (acquisition.FormatRule{Regex: true, Labels: pattern}).Pattern() == nil {
		return "", "expression"
	}
	return pattern, ""
}
