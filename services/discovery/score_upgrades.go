package discovery

import (
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func inspectedLanguages(tracks []contract.EmbeddedTrack) []string {
	var codes []string
	for _, track := range tracks {
		if track.Kind != "audio" || track.Commentary || track.Codec == "" || track.Codec == "unknown" || track.Channels < 1 {
			continue
		}
		if code := medianame.AudioFormatLanguage(track.Language); code != "" && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

// An existing file has no reliable release score by default. Only an
// explicit score target can grant same-resolution replacements of it.
// Recompute the preview outside the state lock. The caller then checks
// the file and monitor revision again before committing the whole batch.
func (s *Service) reviewScore(ctx context.Context, id string, rule *acquisition.MovieRule, target string, baseline *contract.ScoreBaseline, file *contract.FileVersion, active *installedRelease) error {
	if target != "score" {
		if baseline != nil {
			return failure(400, "Use a release score only with the same-resolution score target.")
		}
		return nil
	}
	if id != "" {
		s.mu.Lock()
		j := s.state.Jobs[id]
		s.mu.Unlock()
		if !j.importOnly() {
			rule = j.Rule
		}
	}
	if baseline == nil || file == nil || !file.Verified || rule == nil || len(rule.QualityTiers) > 0 || !validQuality(active.Quality) || active.Quality != file.Quality {
		return failure(409, "Review the current release labels with a resolution-only profile.")
	}
	if s.catalog == nil || s.acquisition == nil {
		return failure(503, "Cannot check the release score.")
	}
	if rule.UsesOriginalLanguage() && !acquisition.ValidOriginalLanguage(file.OriginalLanguage) {
		return failure(409, "Cannot verify the original language for this file. Check TMDB or choose another profile.")
	}
	sample := acquisition.FormatSample{OriginalLanguage: file.OriginalLanguage, SizeBytes: file.Bytes, Suffix: baseline.Suffix, Limits: rule.QualityLimits}
	if rule.UsesLanguage() {
		sample.AudioLanguages = inspectedLanguages(file.Tracks)
	}
	sample.Limits.Quality, sample.Limits.Fallback, sample.Limits.LastChoice = active.Quality, "", ""
	var result acquisition.FormatResult
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if s.catalog.callDelegation(ctx, s.catalog.client, s.acquisition.JoinPath("score-baseline"), "POST", sample, &result) != nil {
		return failure(503, "Could not verify the release score. Check Acquisition and review the labels again.")
	}
	// The original may fail today's minimum or label filters. Only incoming
	// releases must pass them. Reject contradictory evidence about this file.
	if result.Resolution != file.Quality || result.Source == "ambiguous" || file.SourceLabel != "" && file.SourceLabel != result.Source || result.Rejection == "format" || result.Rejection == "resolution" {
		return failure(409, "Enter the current resolution and labels matching the inspected source.")
	}
	if result.Score != baseline.Score {
		return failure(412, "The release score changed. Check the current labels and scoring rules again.")
	}
	active.Score = result.Score
	active.ReviewedScore = true
	return nil
}
