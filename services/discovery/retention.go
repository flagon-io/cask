package discovery

import (
	"context"
	"slices"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (j fulfillmentJob) fallback(library string, target processing.Receipt) *processing.Receipt {
	for _, v := range j.Versions {
		p := v.Release.File
		if !v.Trashed && p.Inode != target.Inode && p.Inode != j.Installed.File.Inode && p.Health(library) == "verified" {
			return &p
		}
	}
	return nil
}

// Caller holds s.mu after fresh manager, ownership and revision checks.
// Trash is metadata only. Never schedule deletion or retry it on startup.
func (s *Service) retainVersion(ctx context.Context, id string, j fulfillmentJob, in contract.VersionWrite) (contract.MonitorResult, error) {
	var none contract.MonitorResult
	idx := slices.IndexFunc(j.Versions, func(v archivedRelease) bool { return v.Release.File.VersionID() == in.VersionID })
	if idx < 0 || !j.canSwitch() || ctx.Err() != nil {
		return none, failure(409, "Review Versions again.")
	}
	j.Versions = slices.Clone(j.Versions)
	v := &j.Versions[idx]
	file := v.Release.File
	save := func() error {
		j.Display.Revision++
		j.Display.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		next := s.state
		putJob(&next, id, j)
		return s.commit(next)
	}
	switch {
	case in.Action == "trash" && !v.Trashed && file.Health(s.roots.library) == "verified":
		v.Trashed = true
	case in.Action == "restore" && v.Trashed && file.Health(s.roots.library) == "verified":
		v.Trashed = false
		v.PurgeID = ""
	case in.Action == "purge" && v.Trashed && in.ConfirmRemoval:
		fallback := j.fallback(s.roots.library, file)
		retry := v.PurgeID != ""
		if fallback == nil || file.Sample == "" || !retry && file.Health(s.roots.library) != "verified" {
			return none, failure(409, "Removal needs a verified backup outside Trash and an unchanged file.")
		}
		if !retry {
			op, err := ident.NewV7()
			if err != nil {
				return none, failure(503, "Cannot prepare removal.")
			}
			v.PurgeID = op
			if err := save(); err != nil {
				return none, err
			}
		}
		if ctx.Err() != nil || processing.PurgeBackup(s.roots.library, j.Installed.File, *fallback, file, v.PurgeID, retry) != nil {
			return none, failure(409, "Could not finish removal. Check storage and reopen Versions.")
		}
		j.Versions = slices.Delete(slices.Clone(j.Versions), idx, idx+1)
	default:
		return none, failure(409, "Backup changed. Review Versions again.")
	}
	if err := save(); err != nil {
		return none, err
	}
	return contract.MonitorResult{Count: 1}, nil
}
