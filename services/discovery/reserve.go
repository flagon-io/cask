package discovery

import (
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"time"

	"github.com/flagon-io/cask/services/discovery/contract"
	"github.com/flagon-io/cask/services/discovery/processing"
)

func (s *Service) reserve() contract.ReserveSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Reserve
}

func (s *Service) saveReserve(in contract.ReserveSettings) (contract.ReserveSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Reserve
	if in.Revision != current.Revision {
		return current, failure(412, "Storage settings changed. Reload to review the latest reserve.")
	}
	if !validStorageBudget(in) {
		return current, failure(400, "Choose 0–100 percent and limits between 0 and 1048576 GiB.")
	}
	if in.Reserve == current.Reserve {
		return current, nil
	}
	if hasBudget(in) && s.roots.remote == "" {
		return current, failure(409, "Configure imports before setting a free space reserve.")
	}
	next := s.state
	next.Reserve = in
	next.Reserve.Revision++
	if err := s.commit(next); err != nil {
		return current, err
	}
	return next.Reserve, nil
}

func (s *Service) registerReserve(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("GET /v1/storage/reserve", true, func(w http.ResponseWriter, r *http.Request, a actor) { response(w, s.reserve(), nil) })
	register("PUT /v1/storage/reserve", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ReserveSettings
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.saveReserve(in)
		response(w, data, err)
	})
}

const capacityUnknown = "Cannot verify storage capacity. Checking again in five minutes."
const capacityLow = "Waiting for free space above the storage reserve. Checking again in five minutes."

type spaceNeed struct {
	conversion bool
	bytes      int64
	usenet     bool
}

// The single dispatch worker checks the bytes pinned by the release ID.
// Reserve the full advertised size until import, counting a pack only once.
// This may temporarily overestimate requirements while a client is writing.
func (s *Service) submissionSpace(id string, j fulfillmentJob) string {
	s.mu.Lock()
	settings := s.state.Reserve
	if !hasBudget(settings) || ((j.Rule == nil || !j.Rule.CopyToLibrary) && settings.MaxUsedPercent == 0 && settings.MaxUsedGiB == 0) {
		s.mu.Unlock()
		return ""
	}
	needs := pendingSpace(s.state.Jobs, id, j)
	s.mu.Unlock()
	return checkBudget(s.roots, 0, needs, func(path string) (processing.Volume, bool) {
		v, ok := processing.Capacity(path)
		if !ok {
			return v, false
		}
		reserve := reserveFloor(settings, v.Total)
		if reserve == ^uint64(0) {
			return v, false
		}
		v.Free -= min(v.Free, reserve)
		return v, true
	})
}

func validStorageBudget(v contract.ReserveSettings) bool {
	return v.GiB >= 0 && v.GiB <= 1048576 && v.MaxUsedGiB >= 0 && v.MaxUsedGiB <= 1048576 && v.MaxUsedPercent >= 0 && v.MaxUsedPercent <= 100
}
func hasBudget(v contract.ReserveSettings) bool { return v.Reserve != (contract.Reserve{}) }

func reserveFloor(v contract.ReserveSettings, total uint64) uint64 {
	floor := uint64(v.GiB) << 30
	if v.MaxUsedPercent == 0 && v.MaxUsedGiB == 0 {
		return floor
	}
	if total == 0 || !validStorageBudget(v) {
		return ^uint64(0)
	}
	if v.MaxUsedPercent > 0 {
		pct := uint64(v.MaxUsedPercent)
		floor = max(floor, total-(total/100*pct+total%100*pct/100))
	}
	if v.MaxUsedGiB > 0 {
		floor = max(floor, total-min(total, uint64(v.MaxUsedGiB)<<30))
	}
	return floor
}
func libraryFloor(v contract.ReserveSettings, path string) uint64 {
	if v.MaxUsedPercent == 0 && v.MaxUsedGiB == 0 {
		return uint64(v.GiB) << 30
	}
	volume, _ := processing.Capacity(path)
	return reserveFloor(v, volume.Total)
}

func pendingSpace(jobs map[string]fulfillmentJob, id string, j fulfillmentJob) []spaceNeed {
	needs := []spaceNeed{{bytes: j.ExpectedBytes, usenet: j.Usenet, conversion: j.conversion()}}
	seen := map[string]bool{}
	for key, v := range jobs {
		if key == id || v.Restoring || v.ExpectedBytes < 1 || v.Hash == "" || (v.Display.Status != "waiting" && v.Display.Status != "importing") {
			continue
		}
		transfer := v.ClientBinding + "/" + v.Hash
		if seen[transfer] {
			continue
		}
		seen[transfer] = true
		needs = append(needs, spaceNeed{bytes: v.ExpectedBytes, usenet: v.Usenet, conversion: v.conversion()})
	}
	return needs
}

func checkBudget(roots importRoots, reserve uint64, needs []spaceNeed, probe func(string) (processing.Volume, bool)) string {
	paths := map[string]processing.Volume{}
	remaining := map[uint64]uint64{}
	load := func(path string) (processing.Volume, bool) {
		if v, ok := paths[path]; ok {
			return v, true
		}
		v, ok := probe(path)
		if !ok || path == "" {
			return v, false
		}
		paths[path] = v
		if _, ok := remaining[v.Device]; !ok {
			remaining[v.Device] = v.Free
		}
		return v, true
	}
	charge := func(v processing.Volume, size uint64) bool {
		free := remaining[v.Device]
		if free < reserve || free-reserve < size {
			return false
		}
		remaining[v.Device] = free - size
		return true
	}
	library, ok := load(roots.library)
	if !ok {
		return capacityUnknown
	}
	for _, need := range needs {
		if need.bytes <= 0 {
			return capacityUnknown
		}
		path := roots.downloads
		if roots.shared && need.usenet {
			path = filepath.Join(filepath.Dir(path), "usenet", "complete")
		}
		downloads, ok := load(path)
		if !ok || roots.shared && downloads.Device != library.Device {
			return capacityUnknown
		}
		size := uint64(need.bytes)
		if !charge(downloads, size) || (!roots.shared || need.conversion) && !charge(library, size) {
			return capacityLow
		}
	}
	return ""
}

// A hold before submission is safe to retry. Never requeue a POST with
// an unknown outcome, and only poll the original transfer after acceptance.
func (s *Service) holdForSpace(id string, j fulfillmentJob, status, reason string) error {
	j.SpaceHold = true
	j.NextAttempt = time.Now().UTC().Add(5*time.Minute + time.Duration(rand.IntN(30))*time.Second)
	if status == "queued" && j.Display.Attempts > 0 {
		j.Display.Attempts--
	}
	_, err := s.saveImport(id, &j, status, reason)
	return err
}
