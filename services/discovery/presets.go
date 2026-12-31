package discovery

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

// Only the operator-managed file beside Discovery state is a source.
// Neither request paths nor remote URLs are accepted.
func (s *Service) reviewPresets() (contract.ProfileReview, error) {
	var none contract.ProfileReview
	const limit = contract.MaxProfileBytes
	const name = "quality-presets.json"
	missing := failure(503, "Place a readable quality-presets.json file up to 1 MiB beside Discovery state.")
	if s.path == "" || filepath.Base(s.path) == name {
		return none, missing
	}
	root, err := os.OpenRoot(filepath.Dir(s.path))
	if err != nil {
		return none, missing
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return none, missing
	}
	file, err := root.Open(name)
	if err != nil {
		return none, missing
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return none, missing
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(raw) > limit {
		return none, missing
	}
	var pack contract.ProfilePack
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&pack) != nil || dec.Decode(new(any)) != io.EOF {
		return none, failure(400, "Use a single Cask quality profile file without extra fields.")
	}
	out, err := s.reviewProfiles(pack)
	if err != nil {
		return none, err
	}
	out.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return out, nil
}

// Restrict overrides to quality settings. The profile name, bindings,
// permissions and tag routing are never supplied by a preset override.
func retainFields(dst *acquisition.QualityLimits, local acquisition.QualityLimits, keep []string) bool {
	value := reflect.ValueOf(dst).Elem()
	saved := reflect.ValueOf(local)
	fields := map[string]int{}
	for i := range value.NumField() {
		key, _, _ := strings.Cut(value.Type().Field(i).Tag.Get("json"), ",")
		if key != "" && key != "-" && key != "fallback" && key != "last_choice" && key != "quality_tiers" && key != "quality_cutoff" {
			fields[key] = i
		}
	}
	for _, key := range keep {
		i, ok := fields[key]
		if !ok {
			return false
		}
		delete(fields, key)
		value.Field(i).Set(saved.Field(i))
		if key == "quality" {
			dst.Fallback, dst.LastChoice = local.Fallback, local.LastChoice
			dst.QualityTiers = local.QualityTiers
			dst.QualityCutoff = local.QualityCutoff
		}
	}
	return true
}

func validOverrides(p contract.QualityProfiles) bool {
	seen := map[string]bool{}
	for _, choice := range p.Overrides {
		saved, ok := profileByName(p.Items, choice.Name)
		if !ok || seen[choice.Name] || len(choice.Keep) == 0 || !retainFields(&saved.QualityLimits, saved.QualityLimits, choice.Keep) {
			return false
		}
		seen[choice.Name] = true
	}
	return true
}

func mergeOverrides(previous []contract.PresetChoice, items []contract.ReleaseProfile, updates map[string][]string) []contract.PresetChoice {
	fields := map[string][]string{}
	for _, item := range previous {
		fields[item.Name] = item.Keep
	}
	for name, keep := range updates {
		fields[name] = keep
	}
	var out []contract.PresetChoice
	for _, p := range items {
		if keep := fields[p.Name]; len(keep) > 0 {
			sorted := slices.Clone(keep)
			slices.Sort(sorted)
			out = append(out, contract.PresetChoice{Name: p.Name, Keep: sorted})
		}
	}
	return out
}

func (s *Service) syncPresets(in contract.PresetUpdate) (contract.QualityProfiles, error) {
	var none contract.QualityProfiles
	review, err := s.reviewPresets()
	if err != nil {
		return none, err
	}
	saved := s.profiles()
	if review.Digest != in.Digest || review.Revision != in.Revision || saved.Revision != in.Revision {
		return none, failure(412, "Shared or saved profiles changed. Review the presets again.")
	}
	invalid := failure(400, "Choose unique shared profiles and valid local fields to keep.")
	if len(in.Choices) == 0 || len(in.Choices) > 16 {
		return none, invalid
	}
	saved.Items = slices.Clone(saved.Items)
	updates := map[string][]string{}
	for _, choice := range in.Choices {
		i := slices.IndexFunc(review.Items, func(r contract.ReviewedProfile) bool { return r.Profile.Name == choice.Name })
		if i < 0 {
			return none, invalid
		}
		row := review.Items[i]
		next := row.Profile
		if row.Existing != "" {
			next.Name = row.Existing
		}
		if _, ok := updates[next.Name]; ok {
			return none, invalid
		}
		updates[next.Name] = choice.Keep
		if row.Existing == "" {
			if len(choice.Keep) > 0 {
				return none, invalid
			}
			saved.Items = append(saved.Items, next)
			continue
		}
		idx := slices.IndexFunc(saved.Items, func(p contract.ReleaseProfile) bool { return p.Name == row.Existing })
		if idx < 0 || !retainFields(&next.QualityLimits, saved.Items[idx].QualityLimits, choice.Keep) {
			return none, invalid
		}
		saved.Items[idx] = next
	}
	return s.storeProfiles(saved, updates)
}
