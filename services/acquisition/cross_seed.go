package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/config"
	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

type crossSeeds struct {
	ctx                    context.Context
	storage                config.Storage
	local, remote, journal string
	searchMu               sync.Mutex
	mu                     sync.Mutex
	jobs                   []contract.CrossSeedJob
}

func (s *Service) ConfigureCrossSeeding(ctx context.Context) error {
	local, remote := os.Getenv("CASK_CROSS_SEED_DIR"), os.Getenv("CASK_CROSS_SEED_ROOT")
	if local == "" && remote == "" {
		return nil
	}
	store := config.MediaStorage()
	for _, root := range []string{local, remote, store.Downloads} {
		if root == "" || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: root}) || runtime.GOOS != "linux" || s.path == "" {
			return errors.New("invalid cross-seed storage configuration")
		}
	}
	if local == store.Downloads || local == store.Library {
		return errors.New("choose a dedicated cross-seed folder")
	}
	seeds := &crossSeeds{ctx: ctx, local: local, remote: remote, storage: store, journal: s.path + ".cross-seeds.json", jobs: []contract.CrossSeedJob{}}
	f, err := os.Open(seeds.journal)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("cannot open cross-seed history")
	}
	if err == nil {
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		if err != nil || len(data) > 1<<20 || json.Unmarshal(data, &seeds.jobs) != nil || len(seeds.jobs) > 100 {
			return errors.New("cannot read cross-seed history")
		}
		changed := false
		for i, job := range seeds.jobs {
			if !ident.ValidV7(job.ID) || !receiptKey.MatchString(job.CandidateID) || !receiptKey.MatchString(job.TargetID) || !receiptKey.MatchString(job.TransferID) {
				return errors.New("invalid cross-seed history")
			}

			if job.Status == "verifying" {
				changed = true
				seeds.jobs[i].Status = "failed"
				seeds.jobs[i].Message = "Interrupted before submission. Check the staging folder before retrying."
				seeds.jobs[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			}
		}
		if changed {
			if err := seeds.store(seeds.jobs); err != nil {
				return err
			}
		}
	}
	s.cross = seeds
	return nil
}

func (s *Service) crossOverview() contract.CrossSeedOverview {
	out := contract.CrossSeedOverview{Sources: []contract.CrossSeedSource{}, Jobs: []contract.CrossSeedJob{}}
	if s.cross == nil {
		return out
	}
	sources, _ := s.selectConnections(func(c savedConnection) bool { return c.PrivateTrackerOrigin != "" })
	for _, c := range sources {
		out.Sources = append(out.Sources, contract.CrossSeedSource{ID: c.ID, Name: c.Name})
	}
	s.cross.mu.Lock()
	defer s.cross.mu.Unlock()
	out.Jobs = append(out.Jobs, s.cross.jobs...)
	return out
}

type seedPlan struct {
	client, source   savedConnection
	driver           adapter.SeedClient
	original         adapter.SeedSnapshot
	transfer, folder string
	match            contract.CrossSeedMatch
	torrent          adapter.Torrent
	layout           adapter.SeedLayout
}

func (x *crossSeeds) sourceFolder(client savedConnection, dir string) (string, bool) {
	base := x.storage.ClientRoot
	if client.RemoteDownloadRoot != "" {
		base = client.RemoteDownloadRoot
	}
	if base == "" || !contract.ValidDownloadMapping(contract.DownloadMapping{RemoteDownloadRoot: base}) || dir != base && !strings.HasPrefix(dir, base+"/") {
		return "", false
	}
	folder := path.Join(client.DownloadSubfolder, strings.TrimPrefix(strings.TrimPrefix(dir, base), "/"))
	if folder == "" {
		folder = "."
	}
	return folder, true
}

func (s *Service) findSeeds(parent context.Context, in contract.CrossSeedSearch, selected string) (contract.CrossSeedMatches, seedPlan, error) {
	out := contract.CrossSeedMatches{Items: []contract.CrossSeedMatch{}}
	var plan seedPlan
	x := s.cross
	if x == nil {
		return out, plan, fail(403, "Cross-seeding is disabled")
	}
	if !ident.ValidV7(in.ClientID) || !ident.ValidV7(in.SourceID) || !receiptKey.MatchString(in.TransferID) || utf8.RuneCountInString(strings.TrimSpace(in.Query)) < 2 || utf8.RuneCountInString(in.Query) > 200 || strings.IndexFunc(in.Query, unicode.IsControl) >= 0 {
		return out, plan, fail(400, "Invalid cross-seed search")
	}
	if !x.searchMu.TryLock() {
		return out, plan, fail(409, "Another cross-seed search is running")
	}
	defer x.searchMu.Unlock()
	ctx, cancel := context.WithTimeout(parent, 40*time.Second)
	defer cancel()
	client, _ := s.connection(in.ClientID)
	source, _ := s.connection(in.SourceID)
	a, _, _ := s.registry.Get(client.Kind)
	b, _, _ := s.registry.Get(source.Kind)
	driver, ok := a.(adapter.SeedClient)
	reader, readable := b.(adapter.SeedSource)
	if !ok || !readable || client.Kind != "deluge" || !s.canSubmit(client) || !source.Enabled || source.PrivateTrackerOrigin == "" {
		return out, plan, fail(409, "Select an enabled Deluge client and a pinned private tracker")
	}
	original, err := driver.SeedSnapshot(ctx, client.driverConnection(), in.TransferID, source.PrivateTrackerOrigin)
	if err != nil {
		return out, plan, fail(409, "Use a fully seeding torrent and a different tracker. Check Deluge and tracker origins.")
	}
	folder, mapped := x.sourceFolder(client, original.Directory)
	if !mapped {
		return out, plan, fail(409, "Check the download mapping for this torrent")
	}
	page, err := s.queryIndexer(ctx, source, reader, manualQuery, indexerRequest{text: strings.TrimSpace(in.Query), limit: 100})
	if err != nil {
		return out, plan, fail(503, "Could not search the private source. Check its health and query limit.")
	}
	out.Limited = page.More
	seen := map[string]bool{}
	for _, r := range page.Items {
		if r.Protocol != "torrent" || r.SizeBytes == nil || *r.SizeBytes != original.Size || r.TorrentURL == "" || r.InfoHash == "" && !source.InspectPrivateEnclosures {
			continue
		}
		if out.Inspected >= 8 || s.reserveQuery(source, manualQuery) != nil {
			out.Limited = true
			break
		}
		out.Inspected++
		file, err := reader.ReadSeed(ctx, source.driverConnection(), r)
		s.observeSource(ctx, source, sourceDownload, err)
		if err != nil {
			if ctx.Err() != nil || queryDeadline(err) != "" {
				out.Limited = true
				break
			}
			continue
		}
		target := file.TransferID(client.ID)
		if seen[target] || original.Contains(file) {
			out.Duplicates++
			continue
		}
		seen[target] = true
		layout, ok := original.Match(file)
		if !ok {
			continue
		}
		title := adapter.CleanTitle(source.driverConnection(), r.Title)
		if title == "" {
			continue
		}
		pin, _ := json.Marshal([]any{client.binding(), source.binding(), in.TransferID, target, original.Directory, original.Files, title})
		item := contract.CrossSeedMatch{ID: adapter.OpaqueID("cross-seed", string(pin)), Title: title, SizeBytes: original.Size, Files: len(layout.Files)}
		out.Items = append(out.Items, item)
		if item.ID == selected {
			plan = seedPlan{client, source, driver, original, in.TransferID, folder, item, file, layout}
			break
		}
	}
	if selected != "" && plan.match.ID == "" {
		return out, plan, fail(409, "The candidate changed or is already in Deluge. Search again.")
	}
	return out, plan, nil
}

func (x *crossSeeds) store(jobs []contract.CrossSeedJob) error {
	data, err := json.Marshal(jobs)
	if err != nil || len(data) > 1<<20 || writeSnapshot(x.journal, data) != nil {
		return fail(503, "Cannot save cross-seed history")
	}
	x.jobs = jobs
	return nil
}
func (x *crossSeeds) previous(id string) (contract.CrossSeedJob, bool) {
	for _, job := range x.jobs {
		if job.CandidateID == id && job.Status != "failed" {
			return job, true
		}
	}
	return contract.CrossSeedJob{}, false
}

func (s *Service) createSeed(ctx context.Context, in contract.CrossSeedCreate) (contract.CrossSeedJob, error) {
	var empty contract.CrossSeedJob
	x := s.cross
	if x == nil {
		return empty, fail(403, "Cross-seeding is disabled")
	}
	if !receiptKey.MatchString(in.CandidateID) {
		return empty, fail(400, "Choose a cross-seed match")
	}
	x.mu.Lock()
	previous, ok := x.previous(in.CandidateID)
	x.mu.Unlock()
	if ok {
		return previous, nil
	}
	_, plan, err := s.findSeeds(ctx, in.Search, in.CandidateID)
	if err != nil {
		return empty, err
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if job, ok := x.previous(in.CandidateID); ok {
		return job, nil
	}
	target := plan.torrent.TransferID(plan.client.ID)
	for _, job := range x.jobs {
		if job.Status == "verifying" {
			return empty, fail(409, "A cross-seed verification is already running")
		}
		if job.TargetID == target && job.Status != "failed" {
			return empty, fail(409, "This torrent has already been submitted or needs review")
		}
	}
	id, err := ident.NewV7()
	if err != nil || ctx.Err() != nil {
		return empty, fail(503, "Cannot start verification")
	}
	job := contract.CrossSeedJob{ID: id, CandidateID: in.CandidateID, TransferID: plan.transfer, TargetID: target, Title: plan.match.Title, SourceName: plan.source.Name, Status: "verifying", Message: "Preparing a separate copy and checking every piece.", UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := x.store(append([]contract.CrossSeedJob{job}, x.jobs[:min(len(x.jobs), 99)]...)); err != nil {
		return empty, err
	}
	go s.runSeed(job, plan)
	return job, nil
}

func (s *Service) runSeed(job contract.CrossSeedJob, plan seedPlan) {
	x := s.cross
	ctx, cancel := context.WithTimeout(x.ctx, 2*time.Hour)
	defer cancel()
	job.Status, job.Message = s.verifyAndSubmit(ctx, job.ID, plan)
	job.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	x.mu.Lock()
	defer x.mu.Unlock()
	jobs := slices.Clone(x.jobs)
	jobs[0] = job
	if x.store(jobs) != nil {
		job.Status = "needs_review"
		job.Message = "Could not save the result. Check Deluge before retrying."
		x.jobs[0] = job
	}
}

func (s *Service) verifyAndSubmit(ctx context.Context, id string, p seedPlan) (string, string) {
	x := s.cross
	root, err := os.OpenRoot(x.local)
	if err != nil {
		return "failed", "Check the cross-seed staging mount."
	}
	defer root.Close()
	if root.Mkdir(id, 0700) != nil {
		return "failed", "Cannot create a private staging folder."
	}
	keep := false
	defer func() {
		if !keep {
			root.RemoveAll(id)
		}
	}()
	dest, err := root.OpenRoot(id)
	if err != nil {
		return "failed", "Cannot open the staging folder."
	}
	defer dest.Close()
	if err := stageSeed(ctx, x.storage.Downloads, p.folder, dest, p.layout); err != nil {
		if errors.Is(err, errPiece) {
			return "failed", "Piece verification failed. Nothing was sent to Deluge."
		}
		return "failed", "Check download mapping, regular files, available space and staging permissions."
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	client, _ := s.connection(p.client.ID)
	source, _ := s.connection(p.source.ID)
	if !s.canSubmit(client) || !source.Enabled || client.binding() != p.client.binding() || source.binding() != p.source.binding() || ctx.Err() != nil {
		return "failed", "Settings changed or verification expired. Search again."
	}
	check, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	fresh, err := p.driver.SeedSnapshot(check, client.driverConnection(), p.transfer, source.PrivateTrackerOrigin)
	if err != nil || !p.original.SameFiles(fresh) || fresh.Contains(p.torrent) {
		return "failed", "Deluge changed or is unavailable. No torrent added."
	}
	// Persist uncertainty before the external write. A crash during file
	// verification is safe to retry. A lost add acknowledgement is not.
	x.mu.Lock()
	pending := slices.Clone(x.jobs)
	pending[0].Status = "needs_review"
	pending[0].Message = "Submission interrupted. Check Deluge and keep the staging folder."
	pending[0].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	data, marshalErr := json.Marshal(pending)
	// Leave the running job marked active in memory until the RPC returns.
	saved := marshalErr == nil && writeSnapshot(x.journal, data) == nil
	x.mu.Unlock()
	if !saved {
		return "failed", "Unable to save submission state. No torrent added."
	}
	conn := client.driverConnection()
	if s.protectTracker(source.PrivateTrackerOrigin) {
		conn.ProtectSeeding = true
	}
	result := p.driver.SubmitSeed(check, conn, p.torrent, path.Join(x.remote, id))
	if result.Status == "blocked" {
		return "failed", "Deluge could not confirm an empty slot for this torrent."
	}
	keep = true // A lost acknowledgement can still mean a live torrent.
	if result.Status != "submitted" {
		return "needs_review", "Deluge did not confirm the add. Keep the staging folder and check Activity."
	}
	return "submitted", "Verified all pieces and added a separate torrent to Deluge."
}
