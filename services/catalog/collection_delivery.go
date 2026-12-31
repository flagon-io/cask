package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) WithCollectionDownloads(dir string) { s.collectionDownloads = dir }

func (s *Service) serveCompletedShelf(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Cask-Admin") != "true" {
		w.WriteHeader(403)
		return
	}
	var in contract.ShelfDelivery
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || !watchable(in.Kind) || !ident.ValidV7(in.DispatchID) || len(in.Files) < 1 || len(in.Files) > 64 {
		w.WriteHeader(422)
		return
	}
	if !s.collectionMu.TryLock() {
		w.WriteHeader(409)
		return
	}
	defer s.collectionMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	out, err := s.reviewPackages(ctx, in.Kind, in.Selection, &in)
	if err != nil {
		w.WriteHeader(409)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func deliveryFolder(in *contract.ShelfDelivery) (string, bool) {
	for name := range in.Files {
		dir, _, multi := strings.Cut(name, "/")
		if multi {
			return dir, true
		}
		break
	}
	return in.DispatchID, false
}

// The saved client mapping can only narrow the configured download mount.
// Pin each directory and refuse symlinks, including intermediate components.
func (s *Service) deliveryRoot(in *contract.ShelfDelivery) (*os.Root, error) {
	if s.collectionDownloads == "" || !ident.ValidV7(in.DispatchID) {
		return nil, errStaleOffer
	}
	root, err := os.OpenRoot(s.collectionDownloads)
	if err != nil {
		return nil, err
	}
	var parts []string
	if in.Subfolder != "" {
		parts = strings.Split(in.Subfolder, "/")
	}
	parts = append(parts, "cask-collections")
	if _, multi := deliveryFolder(in); multi {
		parts = append(parts, in.DispatchID)
	}
	for _, part := range parts {
		if !visibleName(part) {
			root.Close()
			return nil, errStaleOffer
		}
		next, err := pinnedChild(root, part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func inspectDelivery(ctx context.Context, root *os.Root, in *contract.ShelfDelivery, settings contract.PublicationSettings, cache *tagCache, now time.Time) (collectionPackage, error) {
	name, multi := deliveryFolder(in)
	p, err := inspectPackage(ctx, root, in.Kind, name, in.Revision, cache)
	if err != nil || len(p.files) != len(in.Files) {
		return p, errStaleOffer
	}
	for _, file := range p.files {
		key := file.name
		if multi {
			key = name + "/" + key
		}
		if in.Files[key] != file.info.Size() {
			return p, errStaleOffer
		}
	}
	watch := settings.Watches[in.Watch]
	if watch.Identifier == "" || !wantedPackage(in.Kind, p.Item, contract.PublicationSettings{Watches: []contract.PublicationWatch{watch}}, now) {
		return p, errStaleOffer
	}
	id := p.Item.ProviderID
	if watch.ReleaseGroup && p.Item.Metadata != nil {
		id = "group:" + p.Item.Metadata.ReleaseGroup
	}
	if id != in.ProviderID {
		return p, errStaleOffer
	}
	p.sourceName = name
	if !multi {
		file := p.files[0].name
		p.Folder = strings.TrimSuffix(file, path.Ext(file))
		if !visibleName(p.Folder) || in.Kind != "books" {
			return p, errStaleOffer
		}
	}
	return p, nil
}
