package discovery

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"time"

	catalog "github.com/flagon-io/cask/services/catalog/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (j fulfillmentJob) reviewableFolder(m contract.Media) bool {
	return j.Independent && j.checkableFile() && !j.LinkedMovie && !m.UseLinkedSeries && j.LinkedSeriesID == "" && !j.Adopted && j.Published.Library.Sample != "" && j.Published.Health == "unavailable"
}

type folderGroup struct {
	review   contract.MonitorFolder
	target   processing.Movie
	original publication
	folder   processing.FolderReview
	ids      []string
	items    []catalog.MediaIdentity
}

func (s *Service) folderGroup(st state, id string) (folderGroup, error) {
	var group folderGroup
	selected, ok := st.Jobs[id]
	if !ok || !selected.Independent || selected.Published == nil {
		return group, failure(404, "Imported monitor not found.")
	}
	if s.roots.remote == "" || s.sharedOffline(selected) {
		return group, failure(409, "Check library and download mounts.")
	}
	dir := filepath.Dir(selected.Published.Library.Path)
	digest := sha256.New()
	for _, m := range st.Monitors {
		j := st.Jobs[m.ID]
		if j.Published == nil || filepath.Dir(j.Published.Library.Path) != dir {
			continue
		}
		if !j.reviewableFolder(m.Media) || getRoute(st, m.Media.Kind).Enabled {
			return group, failure(409, "Run Check files for this folder. All affected monitors must be stable and managed by Cask.")
		}
		v := m.Media
		movie := processing.Movie{Title: v.Title, Year: v.Year, TMDBID: v.TMDBID, Season: v.SeasonNumber, Episode: v.EpisodeNumber, EpisodeEnd: v.EpisodeEnd, MovieEdition: v.MovieEdition, FilenameTemplate: v.FilenameTemplate, Shared: s.roots.shared}
		p := *j.Published
		review := movie.ReviewFolder(s.roots.library, p.Library, p.MovieFolderInode, "")
		if review.Token == "" || group.review.Action != "" && group.review.Action != review.Action {
			return group, failure(409, "Check the storage mount and original folder. Only a missing or empty folder on the recorded device can be repaired.")
		}
		if m.ID == id {
			group.target, group.original, group.folder = movie, p, review
		}
		group.review.Action = review.Action
		group.review.Backups += len(j.Versions)
		group.ids = append(group.ids, m.ID)
		fmt.Fprintf(digest, "%s:%d:%s;", m.ID, j.Display.Revision, review.Token)
		identity := mediaIdentity(v)
		for ep := v.EpisodeNumber; ep <= max(v.EpisodeNumber, v.EpisodeEnd); ep++ {
			identity.Episode = ep
			group.items = append(group.items, identity)
		}
	}
	if group.folder.Token == "" {
		return group, failure(409, "Check the monitor and run Check files again.")
	}
	group.review.Count = len(group.ids)
	group.review.Revision = selected.Display.Revision
	group.review.Token = fmt.Sprintf("%x", digest.Sum(nil))
	return group, nil
}

func (s *Service) monitorFolder(id string) (contract.MonitorFolder, error) {
	s.mu.Lock()
	snapshot := s.state
	s.mu.Unlock()
	group, err := s.folderGroup(snapshot, id)
	if err != nil {
		return contract.MonitorFolder{}, err
	}
	return group.review, nil
}

func (s *Service) repairMonitorFolder(ctx context.Context, id string, in contract.MovieFolderWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	s.mu.Lock()
	snapshot := s.state
	s.mu.Unlock()
	group, err := s.folderGroup(snapshot, id)
	if err != nil {
		return none, err
	}
	if in.Revision != group.review.Revision || in.Token != group.review.Token {
		return none, failure(412, "Folder or monitors changed. Review again.")
	}
	unavailable := failure(409, "Could not verify that every affected title is missing and unmanaged.")
	if s.catalog == nil {
		return none, unavailable
	}
	target := *s.catalog.target
	target.RawQuery = "fresh=true"
	for batch := range slices.Chunk(group.items, 500) {
		var result catalog.AvailabilityResult
		if s.catalog.callDelegation(ctx, s.catalog.delegationClient, &target, "POST", catalog.AvailabilityQuery{Items: batch}, &result) != nil || len(result.Items) != len(batch) {
			return none, unavailable
		}
		for i, v := range result.Items {
			if v.MediaIdentity != batch[i] || v.State != "no_match" {
				return none, unavailable
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.folderGroup(s.state, id)
	if err != nil || current.review != group.review || ctx.Err() != nil {
		return none, failure(412, "Folder or monitors changed. Review again.")
	}
	folder := current.target.ReviewFolder(s.roots.library, current.original.Library, current.original.MovieFolderInode, current.folder.Token)
	if folder.Inode == 0 {
		return none, failure(409, "Could not verify the folder. Check storage again.")
	}
	next := s.state
	next.Jobs = maps.Clone(next.Jobs)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, key := range current.ids {
		j := next.Jobs[key]
		p := *j.Published
		if p.Library.VacantFolder(s.roots.library) != folder.Inode {
			return none, failure(409, "Folder changed. Run Check files again.")
		}
		p.MovieFolderInode, p.Health = folder.Inode, "missing"
		j.Published = &p
		j.Display.Revision++
		j.Display.UpdatedAt = now
		next.Jobs[key] = j
	}
	if err := s.commit(next); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: len(current.ids)}, nil
}
