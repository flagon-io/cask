package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) serveCollectionInbox(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" || r.Header.Get("X-Cask-Viewer") == "" {
		w.WriteHeader(403)
		return
	}
	kind := r.URL.Query().Get("kind")
	var in contract.CollectionInboxRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if !watchable(kind) || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Selection != "" && len(in.Selection) != 64 {
		w.WriteHeader(422)
		return
	}
	if !s.collectionMu.TryLock() {
		w.WriteHeader(409)
		return
	}
	defer s.collectionMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	out, err := s.reviewInbox(ctx, kind, in.Selection)
	if errors.Is(err, errStaleOffer) {
		w.WriteHeader(409)
		return
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

var errStaleOffer = errors.New("collection offer changed")

type packageFile struct {
	name string
	info fs.FileInfo
}

type collectionPackage struct {
	sourceName string
	contract.CollectionOffer
	files []packageFile
}

func pinnedChild(parent *os.Root, name string) (*os.Root, error) {
	st, err := parent.Lstat(name)
	if err != nil || !st.IsDir() {
		return nil, errCollection
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, errCollection
	}
	got, err := child.Stat(".")
	if err != nil || !os.SameFile(st, got) {
		child.Close()
		return nil, errCollection
	}
	return child, nil
}

func packageEntries(root *os.Root, limit int) ([]os.DirEntry, error) {
	f, err := root.Open(".")
	if err != nil {
		return nil, errCollection
	}
	defer f.Close()
	entries, err := f.ReadDir(limit + 1)
	if err != nil && err != io.EOF || len(entries) > limit {
		return nil, errCollection
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return entries, nil
}

func visibleName(name string) bool {
	return name != "" && tagText(name) == name && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\")
}

// Each package is one flat, complete release. Use the same identity and
// coverage rules as a subsequent inventory of the published folder.
func inspectPackage(ctx context.Context, inbox *os.Root, kind, name string, revision int64, cache *tagCache) (collectionPackage, error) {
	var p collectionPackage
	if !visibleName(name) || (kind == "music" || kind == "audiobooks") && discFolder.MatchString(name) {
		return p, errCollection
	}
	dir, err := pinnedChild(inbox, name)
	if err != nil {
		return p, err
	}
	defer dir.Close()
	files, err := packageEntries(dir, 64)
	if err != nil || len(files) == 0 || (kind == "books" || kind == "magazines") && len(files) != 1 {
		return p, errCollection
	}
	g := newCollectionGroup(kind, name)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%s\x00", kind, revision, name)
	for _, entry := range files {
		file := entry.Name()
		ext := filepath.Ext(file)
		stem := strings.TrimSuffix(file, ext)
		format := strings.TrimPrefix(strings.ToLower(ext), ".")
		if !visibleName(file) || stem == "" || !slices.Contains(collectionFormats[kind], format) {
			return p, errCollection
		}
		info, err := dir.Lstat(file)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > (8<<30)-p.Bytes {
			return p, errCollection
		}
		if kind == "books" {
			g = newCollectionGroup(kind, filepath.Join(name, stem))
		}
		if kind == "magazines" {
			g = magazineIssue(name, stem)
		}
		tags, err := cache.read(ctx, dir, name, file, kind, format, info)
		if err != nil || tags.Pending || tags.Unreadable || tags.Conflict {
			return p, errCollection
		}
		g.add(kind, stem, format, 1, false, false, tags)
		st := info.Sys().(*syscall.Stat_t)
		fmt.Fprintf(h, "%s\x00%d:%d:%d:%d:%v\x00", file, st.Dev, st.Ino, info.Size(), info.ModTime().UnixNano(), st.Ctim)
		p.Bytes += info.Size()
		p.files = append(p.files, packageFile{file, info})
	}
	p.Item = g.finish(kind)
	if p.Item.State != "complete" || p.Item.ProviderID == "" {
		return p, errCollection
	}
	p.Selection = hex.EncodeToString(h.Sum(nil))
	p.Folder = name
	return p, nil
}

// Only suggest a watched edition or creator. Never replace an edition in
// place. A lossless album with a different release ID can satisfy a group.
func wantedPackage(kind string, item contract.CollectionEntry, settings contract.PublicationSettings, now time.Time) bool {
	for _, watch := range settings.Watches {
		if watch.FirstDate != "" && watch.FirstDate > now.Format(time.DateOnly) {
			continue
		}
		if kind == "magazines" {
			prefix := watchKey(kind, watch) + "#"
			if !strings.HasPrefix(item.ProviderID, prefix) {
				continue
			}
			n, err := strconv.Atoi(strings.TrimPrefix(item.ProviderID, prefix))
			first, _ := time.Parse(time.DateOnly, watch.FirstDate)
			if err != nil || n < watch.FirstIssue {
				continue
			}
			index := n - watch.FirstIssue
			if watch.Frequency == "calendar" && index != 0 {
				index = 1 + slices.IndexFunc(watch.FollowingIssues, func(i contract.IssueDate) bool { return i.Number == n })
			}
			if number, date := scheduledIssue(watch, first, index); number == n && !date.After(now) {
				return true
			}
			continue
		}
		if watch.Identifier == "" && kind != "music" && kind != "books" && kind != "audiobooks" {
			continue
		}
		row := publicationReport(kind, contract.PublicationSettings{Watches: []contract.PublicationWatch{watch}}, []contract.CollectionEntry{item}, now).Items[0]
		if row.Present == 1 {
			return true
		}
	}
	return false
}

func (s *Service) reviewInbox(ctx context.Context, kind, selection string) (contract.CollectionInbox, error) {
	return s.reviewPackages(ctx, kind, selection, nil)
}

func (s *Service) reviewPackages(ctx context.Context, kind, selection string, delivery *contract.ShelfDelivery) (contract.CollectionInbox, error) {
	out := contract.CollectionInbox{Offers: []contract.CollectionOffer{}}
	db, err := s.progressStore()
	if err != nil || s.library == "" {
		return out, errCollection
	}
	settings, _, err := readWatches(ctx, db, kind)
	if err != nil {
		return out, err
	}
	root, err := os.OpenRoot(s.library)
	if err != nil {
		return out, errCollection
	}
	defer root.Close()
	shelf, err := pinnedChild(root, kind)
	if err != nil {
		return out, err
	}
	defer shelf.Close()
	var inbox *os.Root
	if delivery == nil {
		inbox, err = pinnedChild(shelf, ".incoming")
	} else {
		if delivery.Revision != settings.Revision || delivery.Watch < 0 || delivery.Watch >= len(settings.Watches) {
			return out, errStaleOffer
		}
		inbox, err = s.deliveryRoot(delivery)
	}
	if err != nil {
		return out, err
	}
	defer inbox.Close()

	now := time.Now().UTC()
	cache := &tagCache{remaining: 128, fresh: map[string][]byte{}}
	var candidates []collectionPackage
	seen := map[string]int{}
	if delivery != nil {
		p, err := inspectDelivery(ctx, inbox, delivery, settings, cache, now)
		if err != nil {
			return out, err
		}
		candidates = append(candidates, p)
		seen[p.Item.ProviderID] = 1
	} else {
		entries, err := packageEntries(inbox, 32)
		if err != nil {
			return out, err
		}
		out.Skipped = len(entries)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			p, err := inspectPackage(ctx, inbox, kind, entry.Name(), settings.Revision, cache)
			if err != nil {
				continue
			}
			seen[p.Item.ProviderID]++
			if wantedPackage(kind, p.Item, settings, now) {
				candidates = append(candidates, p)
			}
		}
	}
	check := func() (map[string]bool, error) {
		state, _, err := readWatches(ctx, db, kind)
		if err != nil || state.Revision != settings.Revision {
			return nil, errStaleOffer
		}
		tags, err := loadCollectionTags(ctx, db, kind)
		if err != nil {
			return nil, err
		}
		live, err := scanWithTags(ctx, s.library, kind, tags)
		if err != nil {
			return nil, err
		}
		active, err := root.Lstat(kind)
		pinned, e := shelf.Stat(".")
		if err != nil || e != nil || !os.SameFile(active, pinned) {
			return nil, errStaleOffer
		}
		ids := map[string]bool{}
		for _, item := range live {
			if item.Metadata != nil && item.Metadata.Pending > 0 {
				return nil, errCollection
			}
			if item.ProviderID != "" {
				ids[item.ProviderID] = true
			}
		}
		// Another edition can fill a release group between search and delivery.
		// Recheck the whole group before offering or publishing a second copy.
		if delivery != nil && state.Watches[delivery.Watch].ReleaseGroup {
			row := publicationReport(kind, state, live, now).Items[delivery.Watch]
			if row.Missing != 1 && row.Lossy != 1 {
				return nil, errStaleOffer
			}
		}
		return ids, nil
	}
	ids, err := check()
	if err != nil {
		return out, err
	}
	for _, p := range candidates {
		id := p.Item.ProviderID
		if ids[id] || seen[id] != 1 {
			continue
		}
		if _, err := shelf.Lstat(p.Folder); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if selection == "" {
			out.Offers = append(out.Offers, p.CollectionOffer)
			continue
		}
		if selection == p.Selection {
			err := publishPackage(ctx, shelf, inbox, p, func() error {
				current, err := check()
				if err != nil {
					return err
				}
				if delivery != nil {
					fresh, err := s.deliveryRoot(delivery)
					if err != nil {
						return err
					}
					defer fresh.Close()
					if !sameChild(fresh, ".", inbox) {
						return errStaleOffer
					}
				}
				if current[id] {
					return errStaleOffer
				}
				return nil
			})
			out.Imported = err == nil
			return out, err
		}
	}
	if selection != "" {
		return out, errStaleOffer
	}
	out.Skipped = max(0, out.Skipped-len(out.Offers))
	return out, nil
}
