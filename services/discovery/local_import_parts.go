package discovery

import (
	"context"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

// Preserve the original source field for single-file plans. A movie set
// also binds the complete ordered list including the first disc.
type intakeSource struct {
	Source processing.Receipt   `json:"source"`
	Parts  []processing.Receipt `json:"parts,omitempty"`
}

func (src intakeSource) receipts() []processing.Receipt {
	if len(src.Parts) > 0 {
		return src.Parts
	}
	return []processing.Receipt{src.Source}
}

func (src intakeSource) key() string {
	if len(src.Parts) > 0 {
		return assignmentDigest(src.Parts)
	}
	return assignmentDigest(src.Source)
}

func intakeDisc(p processing.Receipt) (stem, family string, number, total int) {
	name := filepath.ToSlash(p.Path)
	dir, file := path.Split(name)
	base, family, number, total := medianame.MoviePart(strings.TrimSuffix(file, path.Ext(file)))
	if base == "" || number == 0 {
		return "", "", 0, 0
	}
	return dir + base, strings.ToLower(family), number, total
}

// Do not assume the highest disc number is the last disc. Reject gaps,
// duplicate or aliased files, mixed markers and contradictory totals.
func orderedDiscs(group []processing.Receipt) ([]processing.Receipt, bool) {
	n := len(group)
	if n < 2 || n > 12 {
		return nil, false
	}
	stem, family, _, _ := intakeDisc(group[0])
	ordered := make([]processing.Receipt, n)
	seen := map[[2]uint64]bool{}
	var size int64
	for _, p := range group {
		base, marker, num, total := intakeDisc(p)
		inode := [2]uint64{p.Device, p.Inode}
		if base != stem || family != marker || total != n || num < 1 || num > n || ordered[num-1].Path != "" ||
			p.Inode == 0 || seen[inode] || p.Sample == "" || p.Size <= 0 || p.Size > math.MaxInt64-size {
			return nil, false
		}
		seen[inode] = true
		size += p.Size
		ordered[num-1] = p
	}
	return ordered, true
}

func discProblem(group []processing.Receipt, total int) string {
	if total < 2 || total > 12 {
		return "Label every movie disc with its number and total, from 2 to 12 discs."
	}
	seen := make([]bool, total)
	for _, p := range group {
		_, _, n, count := intakeDisc(p)
		if count != total || n < 1 || n > total || seen[n-1] {
			return "Check for duplicate discs or mismatched totals, then scan again."
		}
		seen[n-1] = true
	}
	if i := slices.Index(seen, false); i >= 0 {
		return fmt.Sprintf("Missing disc %d of %d. Complete the set and scan again.", i+1, total)
	}
	return "Use distinct files and matching disc labels, then scan again."
}

func groupIntakeDiscs(files []contract.LocalImportSource, sources map[string]intakeSource) []contract.LocalImportSource {
	groups := map[string][]processing.Receipt{}
	for _, file := range files {
		p := sources[file.SourceKey].Source
		if stem, _, _, _ := intakeDisc(p); stem != "" && file.Episode == 0 {
			groups[stem] = append(groups[stem], p)
		}
	}
	out := files[:0]
	for _, file := range files {
		src, ok := sources[file.SourceKey]
		if !ok {
			continue
		}
		stem, _, _, total := intakeDisc(src.Source)
		parts, ok := orderedDiscs(groups[stem])
		if !ok || file.Episode != 0 {
			if file.Episode == 0 && stem != "" && (total > 0 || intakeMovieLabel.MatchString(medianame.Words(path.Base(stem)))) {
				file.Problem = discProblem(groups[stem], total)
				delete(sources, file.SourceKey)
			}
			out = append(out, file)
			continue
		}
		set := intakeSource{Source: parts[0], Parts: parts}
		row := contract.LocalImportSource{Name: strings.TrimPrefix(stem, intakeDir+"/"), SourceKey: set.key()}
		for _, p := range parts {
			delete(sources, assignmentDigest(p))
			row.Size += p.Size
			row.Parts = append(row.Parts, strings.TrimPrefix(filepath.ToSlash(p.Path), intakeDir+"/"))
		}
		sources[row.SourceKey] = set
		out = append(out, row)
	}
	return out
}

// Strip only the verified terminal disc label for title matching. Real
// file operations always use the original paths and pinned receipts.
func (src intakeSource) matchName() string {
	name := filepath.ToSlash(src.Source.Path)
	if len(src.Parts) == 0 {
		return name
	}
	stem, _, _, _ := intakeDisc(src.Source)
	return stem + path.Ext(name)
}

func (src intakeSource) quality(ctx context.Context, root string) string {
	var quality string
	for _, p := range src.receipts() {
		info, err := p.InspectStreams(ctx, root)
		if err != nil || !validQuality(info.Quality) || quality != "" && info.Quality != quality {
			return ""
		}
		quality = info.Quality
	}
	return quality
}

func (src intakeSource) current(root string) bool {
	for _, p := range src.receipts() {
		if p.DownloadHealth(root) != "verified" {
			return false
		}
	}
	return true
}

func (src intakeSource) preview(movie processing.Movie) (contract.LocalImportPreview, error) {
	dir, stem, err := movie.PreviewName()
	if err != nil {
		return contract.LocalImportPreview{}, err
	}
	out := contract.LocalImportPreview{Quality: movie.VerifiedQuality}
	for i, part := range src.receipts() {
		ext := strings.ToLower(filepath.Ext(part.Path))
		name := strings.TrimPrefix(filepath.ToSlash(part.Path), intakeDir+"/")
		out.Size += part.Size
		if len(src.Parts) == 0 {
			out.Name, out.Destination = name, path.Join(dir, stem+ext)
			return out, nil
		}
		dst := path.Join(dir, stem+processing.DiscSuffix(i+1, len(src.Parts))+ext)
		out.Parts = append(out.Parts, contract.LocalImportDisc{Name: name, Destination: dst, Size: part.Size})
	}
	base, _, _, _ := intakeDisc(src.Source)
	out.Name, out.Destination = strings.TrimPrefix(base, intakeDir+"/"), dir
	return out, nil
}

func (src intakeSource) valid(c contract.LocalImportChoice) bool {
	if len(src.Parts) != c.PartCount || src.key() != c.SourceKey {
		return false
	}
	if len(src.Parts) > 0 {
		ordered, ok := orderedDiscs(src.Parts)
		if !ok || c.Kind != "movie" || c.MovieEdition != "" || src.Source != ordered[0] || !slices.Equal(ordered, src.Parts) {
			return false
		}
	}
	for _, p := range src.receipts() {
		name := filepath.ToSlash(p.Path)
		if !filepath.IsLocal(p.Path) || path.Clean(name) != name || !strings.HasPrefix(name, intakeDir+"/") || p.Sample == "" || p.Size <= 0 {
			return false
		}
	}
	return true
}
