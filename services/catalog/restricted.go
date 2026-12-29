package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

// Only this handler can reach private metadata. Never build a shared Item,
// title match, playback record, notification or provider lookup from it.
type restrictedCatalog struct {
	root, subject, state string
	mu                   sync.Mutex
	scanMu               sync.Mutex
}

type privateList struct {
	Revision int               `json:"revision"`
	Titles   map[string]string `json:"titles"`
}

const privateLimit = 1 << 20

func (s *Service) ConfigureRestricted(root, subject string) error {
	if root == "" && subject == "" {
		return nil
	}
	bad := errors.New("restricted catalog requires one account ID and a separate absolute directory")
	if subject == "" || subject == "*" || len(subject) > 256 || strings.ContainsAny(subject, ",;") || strings.IndexFunc(subject, unicode.IsSpace) >= 0 || strings.IndexFunc(subject, unicode.IsControl) >= 0 || !filepath.IsAbs(root) || filepath.Clean(root) != root || filepath.Dir(root) == root || s.configPath == "" {
		return bad
	}
	if s.library != "" {
		shared, err := filepath.Abs(s.library)
		if err != nil {
			return bad
		}
		for _, pair := range [][2]string{{root, shared}, {shared, root}} {
			rel, err := filepath.Rel(pair[0], pair[1])
			if err != nil || filepath.IsLocal(rel) {
				return bad
			}
		}
		if a, err := os.Stat(shared); err == nil {
			if b, err := os.Stat(root); err == nil && os.SameFile(a, b) {
				return bad
			}
		}
	}
	// Reject symlink aliases for either configured root, even through parents.
	for _, p := range []string{root, s.library} {
		if p == "" {
			continue
		}
		absolute, err := filepath.Abs(p)
		if err != nil {
			return bad
		}
		for p := absolute; filepath.Dir(p) != p; p = filepath.Dir(p) {
			st, err := os.Lstat(p)
			if err != nil && !errors.Is(err, os.ErrNotExist) || err == nil && st.Mode()&fs.ModeSymlink != 0 {
				return bad
			}
		}
	}
	s.restricted = &restrictedCatalog{root: root, subject: subject, state: s.configPath + ".restricted-" + matchDigest(subject, root) + ".json"}
	return nil
}

func (c *restrictedCatalog) load() (privateList, error) {
	var out privateList
	f, err := os.Open(c.state)
	if errors.Is(err, os.ErrNotExist) {
		return privateList{Titles: map[string]string{}}, nil
	}
	if err != nil {
		return out, errPersistence
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, privateLimit+1))
	if err != nil || len(data) > privateLimit || json.Unmarshal(data, &out) != nil || out.Titles == nil || len(out.Titles) > 500 || out.Revision < 0 {
		return out, errPersistence
	}
	for key, title := range out.Titles {
		provider, id, _ := strings.Cut(key, ":")
		if !validRestricted(provider, id, title) {
			return out, errPersistence
		}
	}
	return out, nil
}

func validRestricted(provider, id, title string) bool {
	return (provider == "stashdb" || provider == "tpdb") && releaseUUID.MatchString(id) && title != "" && title == strings.TrimSpace(title) && utf8.RuneCountInString(title) <= 200 && strings.IndexFunc(title, unicode.IsControl) < 0
}

func (c *restrictedCatalog) watch(in contract.RestrictedWatch) (contract.RestrictedRevision, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out contract.RestrictedRevision
	if !validRestricted(in.Provider, in.ProviderID, in.Title) {
		return out, 422
	}
	list, err := c.load()
	if err != nil {
		return out, 503
	}
	if list.Revision != in.Revision {
		return out, 412
	}
	key := in.Provider + ":" + strings.ToLower(in.ProviderID)
	_, exists := list.Titles[key]
	if exists != in.Follow {
		if in.Follow {
			if len(list.Titles) >= 500 {
				return out, 409
			}
			list.Titles[key] = in.Title
		} else {
			delete(list.Titles, key)
		}
		list.Revision++
		if savePrivate(c.state, list, privateLimit) != nil {
			return out, 503
		}
	}
	return contract.RestrictedRevision{Revision: list.Revision}, 200
}

var privateTag = regexp.MustCompile(`(?i)^(.+?)\s+\{(stashdb|tpdb)-([0-9a-f-]+)\}$`)

func (c *restrictedCatalog) search(ctx context.Context, q contract.RestrictedSearch) (contract.RestrictedPage, error) {
	out := contract.RestrictedPage{Items: []contract.RestrictedEntry{}}
	if !c.scanMu.TryLock() {
		return out, errCollection
	}
	defer c.scanMu.Unlock()
	c.mu.Lock()
	list, err := c.load()
	c.mu.Unlock()
	if err != nil {
		return out, err
	}
	out.Revision = list.Revision
	items := map[string]contract.RestrictedEntry{}
	for key, title := range list.Titles {
		provider, id, _ := strings.Cut(key, ":")
		items[key] = contract.RestrictedEntry{Title: title, Provider: provider, ProviderID: id, Watched: true, Status: "missing"}
	}
	root, err := os.OpenRoot(c.root)
	if err != nil {
		return out, errCollection
	}
	defer root.Close()
	remaining := 250000
	var visit func(*os.Root, string, int) error
	visit = func(dir *os.Root, studio string, depth int) error {
		if depth > 8 {
			return errCollection
		}
		d, err := dir.Open(".")
		if err != nil {
			return errCollection
		}
		defer d.Close()
		for {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			batch, err := d.ReadDir(128)
			if err == io.EOF {
				return nil
			}
			remaining -= len(batch)
			if err != nil || remaining < 0 {
				return errCollection
			}
			for _, entry := range batch {
				name := entry.Name()
				if strings.HasPrefix(name, ".") || entry.Type()&fs.ModeSymlink != 0 {
					continue
				}
				if !utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
					return errCollection
				}
				if entry.IsDir() {
					sub, err := dir.OpenRoot(name)
					if err != nil {
						return errCollection
					}
					err = visit(sub, name, depth+1)
					sub.Close()
					if err != nil {
						return err
					}
					continue
				}
				ext := filepath.Ext(name)
				switch strings.ToLower(ext) {
				case ".mp4", ".mkv", ".webm", ".avi", ".mov", ".m4v":
				default:
					continue
				}
				info, err := entry.Info()
				if err != nil {
					return errCollection
				}
				if !info.Mode().IsRegular() {
					continue
				}
				title := strings.TrimSuffix(name, ext)
				item := contract.RestrictedEntry{Studio: studio, Title: title, Files: 1, Status: "unmatched"}
				key := matchDigest(dir.Name(), name)
				if m := privateTag.FindStringSubmatch(title); m != nil {
					provider, id := strings.ToLower(m[2]), strings.ToLower(m[3])
					if validRestricted(provider, id, m[1]) {
						key = provider + ":" + id
						prev := items[key]
						item.Provider, item.ProviderID, item.Title = provider, id, m[1]
						item.Files += prev.Files
						item.Watched = prev.Watched
						item.Status = "available"
						if prev.Files > 0 {
							item.Status = "conflict"
							if prev.Title < item.Title || prev.Title == item.Title && prev.Studio < item.Studio {
								item.Title, item.Studio = prev.Title, prev.Studio
							}
						}
					}
				}
				if info.Size() == 0 {
					item.Status = "conflict"
				}
				items[key] = item
				if len(items) > 20500 {
					return errCollection
				}
			}
		}
	}
	if err := visit(root, "", 0); err != nil {
		return out, err
	}
	needle := strings.TrimSpace(strings.ToLower(q.Query))
	var keys []string
	for key, item := range items {
		if item.Status == "missing" {
			out.Missing++
		} else if q.Missing {
			continue
		}
		if strings.Contains(strings.ToLower(item.Title+" "+item.Studio+" "+item.Provider+" "+item.ProviderID), needle) {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(a, b string) int {
		if diff := strings.Compare(items[a].Title, items[b].Title); diff != 0 {
			return diff
		}
		return strings.Compare(a, b)
	})
	out.Total = len(keys)
	for _, key := range keys[min(q.Offset, len(keys)):min(q.Offset+50, len(keys))] {
		out.Items = append(out.Items, items[key])
	}
	return out, nil
}

func (s *Service) registerRestricted(mux *http.ServeMux, token string) {
	for _, op := range []string{"GET /v1/restricted/access", "POST /v1/restricted/search", "PUT /v1/restricted/watches"} {
		mux.Handle(op, auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("X-Cask-Admin") != "true" {
				w.WriteHeader(403)
				return
			}
			c := s.restricted
			allowed := c != nil && r.Header.Get("X-Cask-Viewer") == c.subject
			if r.Method == "GET" {
				json.NewEncoder(w).Encode(contract.RestrictedAccess{Enabled: allowed})
				return
			}
			if !allowed {
				w.WriteHeader(403)
				return
			}
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			d.DisallowUnknownFields()
			if r.Method == "PUT" {
				var in contract.RestrictedWatch
				if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
					w.WriteHeader(422)
					return
				}
				out, code := c.watch(in)
				w.WriteHeader(code)
				if code == 200 {
					json.NewEncoder(w).Encode(out)
				}
				return
			}
			var in contract.RestrictedSearch
			if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.Offset < 0 || in.Offset > 20500 || utf8.RuneCountInString(in.Query) > 120 {
				w.WriteHeader(422)
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
			defer cancel()
			out, err := c.search(ctx, in)
			if err != nil {
				w.WriteHeader(503)
				return
			}
			json.NewEncoder(w).Encode(out)
		})))
	}
}
