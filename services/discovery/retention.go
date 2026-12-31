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
func (s *Service) retainVersion(ctx context.Context, id string, j fulfillmentJob, in contract.VersionWrite, automatic bool) (contract.MonitorResult, error) {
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
	case (in.Action == "pin" || in.Action == "unpin") && !v.Trashed && v.PurgeID == "" && !automatic && file.Health(s.roots.library) == "verified":
		pin := in.Action == "pin"
		if v.Release.Pinned == pin {
			return contract.MonitorResult{Count: 1}, nil
		}
		v.Release.Pinned = pin
	case in.Action == "trash" && !v.Release.Pinned && !v.Trashed && file.Health(s.roots.library) == "verified":
		v.Trashed = true
	case in.Action == "restore" && v.Trashed && file.Health(s.roots.library) == "verified":
		v.Trashed = false
		v.PurgeID = ""
	case !v.Release.Pinned && (in.Action == "purge" && v.Trashed && in.ConfirmRemoval || automatic && !v.Trashed):
		if automatic {
			if !j.canRotate() || j.KeepBackups < 1 || len(j.Versions) != j.KeepBackups+1 || idx != j.rotationIndex() {
				return none, failure(409, "Backup policy changed.")
			}
			v.Trashed = true
		}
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

// Preserve the adopted original even after a swap, recovery or restart.
// Protect all unclassified versions from installations predating this marker.
func (j fulfillmentJob) protectedOriginal(v installedRelease) bool {
	return j.Adopted && !v.ImportedUpgrade
}

func (j fulfillmentJob) rotationIndex() int {
	for i := len(j.Versions) - 1; i >= 0; i-- {
		if !j.Versions[i].Release.Pinned && !j.protectedOriginal(j.Versions[i].Release) {
			return i
		}
	}
	return -1
}

func (j fulfillmentJob) canRotate() bool {
	return j.canSwitch() && (!j.Installed.Pinned && !j.protectedOriginal(*j.Installed) || j.rotationIndex() >= 0) && !j.Installed.CompatibleCopy && j.Installed.File.Sample != "" && len(j.Versions) > 0 && !slices.ContainsFunc(j.Versions, func(v archivedRelease) bool {
		return v.Trashed || v.PurgeID != "" || v.Release.CompatibleCopy || v.Release.File.Sample == ""
	})
}

// Only the worker that just committed a new upgrade may initiate rotation.
// An interruption leaves an explicit purge record for manual review. Never
// retry it on startup or remove a second file to catch up.
func (s *Service) rotateAfterUpgrade(ctx context.Context, id string, j fulfillmentJob) {
	idx := j.rotationIndex()
	if j.KeepBackups < 1 || len(j.Versions) != j.KeepBackups+1 || idx < 0 || !j.canRotate() {
		return
	}
	info, _, err := s.inspectVersions(ctx, id)
	if err != nil || info.Revision != j.Display.Revision || info.Missing || len(info.Backups) != len(j.Versions) || slices.ContainsFunc(info.Backups, func(v contract.FileVersion) bool { return !v.Verified }) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, ok := s.state.Jobs[id]
	if !ok || current.Display.ID != j.Display.ID || current.Display.Revision != j.Display.Revision || ctx.Err() != nil {
		return
	}
	oldest := info.Backups[idx]
	if oldest.Pinned || oldest.ProtectedOriginal || oldest.ID != j.Versions[idx].Release.File.VersionID() {
		return
	}
	_, _ = s.retainVersion(ctx, id, current, contract.VersionWrite{VersionAction: contract.VersionAction{VersionID: oldest.ID}}, true)
}
