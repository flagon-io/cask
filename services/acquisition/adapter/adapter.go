// Package adapter defines the trusted integration boundary.
// Transfer engines remain external. New adapters are registered at composition
// time, not loaded from untrusted executable plugins.
package adapter

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/flagon-io/cask/pkg/medianame"
	"github.com/flagon-io/cask/pkg/vpnroute"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Connection is an internal credential-bearing snapshot, never a public DTO.
type Connection struct {
	Temporary                 bool
	RSSCookie                 string
	ObserveTrackers           bool
	InspectPrivateEnclosures  bool
	ArchiveLimitGiB           int
	ProtectSeeding            bool
	PrivateTrackerOrigin      string
	ID, URL, Username, Secret string
	FlareSolverrURL           string
	AllowSubmissions          bool
	Revision                  int
}

// Release and Transfer retain upstream identity only inside acquisition.
// The service assigns public opaque IDs and normalizes observations.
type Release struct {
	RSSLastSeen                            string
	TMDBID                                 int
	Identity, Protocol, Title, PublishedAt string
	Magnet, NZBURL, TorrentURL, InfoHash   string `json:"-"`
	SizeBytes                              *int64
	Seeders                                *int
	Categories                             []int
}
type Transfer struct {
	Buffer                                        *contract.TransferBuffer
	TrackerOrigins                                []string `json:"-"`
	SeedingSeconds                                *int64
	RatioAction                                   string
	StopRatio                                     *float64
	Label, Category                               string
	AddedUnix                                     int64
	UploadBytesPerSecond, UploadedBytes           *int64
	ShareRatio                                    *float64
	Identity, Protocol, Title, Status             string
	Progress                                      *float64
	SizeBytes, DownloadBytesPerSecond, ETASeconds *int64
}

type Adapter interface {
	Definition() contract.AcquisitionAdapter
	// Validate may enforce upstream-specific credential formats; passwords
	// are never subject to Cask's account policy. Errors must not include secrets.
	Validate(Connection) error
}
type FeedReader interface {
	Adapter
	Recent(context.Context, Connection, []int, int, int) ([]Release, bool, error)
}

type Searcher interface {
	Adapter
	Capabilities(context.Context, Connection) (contract.AcquisitionCapabilities, error)
	Search(context.Context, Connection, string, []int, int, int) ([]Release, bool, error)
}

// SearchPage counts positions in the raw response. Filtering malformed or
// duplicate entries can leave a short or even empty page with more to read.
type SearchPage struct {
	Items      []Release
	More       bool
	NextOffset int
}

type PagedSearcher interface {
	Searcher
	Page(context.Context, Connection, string, *TVQuery, []int, int, int) (SearchPage, error)
}

// TVSearcher accepts separate series and episode coordinates. Episode zero
// means a season pack, while season zero identifies specials.
type TVSearcher interface {
	Searcher
	SearchTV(context.Context, Connection, TVQuery, []int, int, int) ([]Release, bool, error)
}

type TVQuery struct {
	Title           string
	Season, Episode int
}

// MagnetClient is opt-in and can only create a new transfer.
type MagnetClient interface {
	Adapter
	SubmitMagnet(context.Context, Connection, string) contract.MovieResult
}

// FolderClient supports choosing a destination for a new transfer only.
type FolderClient interface {
	MagnetClient
	SubmitMagnetTo(context.Context, Connection, string, string) contract.MovieResult
}

// SubmissionPolicy lets an adapter keep existing read-only connections read-only.
type SubmissionPolicy interface {
	RequiresSubmissionOptIn() bool
}
type PackReader interface {
	CompletedEpisode(context.Context, Connection, string, medianame.PackEpisode) contract.TransferFile
}

type Observer interface {
	Adapter
	Observe(context.Context, Connection) ([]Transfer, bool, error)
}

// Clients previously used only for observation require an explicit grant.
const SubmissionOptIn = "submission_opt_in"

const SearchCapability = "search"
const ObserveCapability = "observe_transfers"

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

type entry struct {
	driver     Adapter
	definition contract.AcquisitionAdapter
}
type Registry struct {
	entries map[string]entry
	order   []string
}

func clone(d contract.AcquisitionAdapter) contract.AcquisitionAdapter {
	d.Protocols = slices.Clone(d.Protocols)
	d.Capabilities = slices.Clone(d.Capabilities)
	d.EndpointSchemes = slices.Clone(d.EndpointSchemes)
	d.Authentication = slices.Clone(d.Authentication)
	return d
}
func validList(values []string) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !identifier.MatchString(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return len(values) > 0
}
func NewRegistry(drivers ...Adapter) (*Registry, error) {
	r := &Registry{entries: map[string]entry{}}
	for _, a := range drivers {
		if a == nil {
			return nil, errors.New("nil acquisition adapter")
		}
		d := clone(a.Definition())
		if !identifier.MatchString(d.ID) || d.Name == "" || !validList(d.Protocols) || !validList(d.EndpointSchemes) || !validList(d.Authentication) {
			return nil, errors.New("invalid acquisition adapter definition")
		}
		if _, exists := r.entries[d.ID]; exists {
			return nil, fmt.Errorf("duplicate acquisition adapter %s", d.ID)
		}
		for _, mode := range d.Authentication {
			if !slices.Contains([]string{"none", "api_key", "password", "username_password", "cookie"}, mode) || mode == "cookie" && d.ID != TorrentRSS {
				return nil, errors.New("invalid authentication mode")
			}
		}
		d.Capabilities = []string{}
		if _, ok := a.(Searcher); ok {
			d.Capabilities = append(d.Capabilities, SearchCapability)
		}
		if _, ok := a.(*indexerAdapter); ok && d.ID != TorrentRSS {
			d.Capabilities = append(d.Capabilities, "flaresolverr")
			if slices.Contains(d.Protocols, "torrent") || slices.Contains(d.Protocols, "usenet") {
				d.Capabilities = append(d.Capabilities, "media_categories")
			}
		}
		if _, ok := a.(NZBClient); ok {
			d.Capabilities = append(d.Capabilities, "submit_nzb", SubmissionOptIn)
		}
		_, magnets := a.(MagnetClient)
		_, torrents := a.(TorrentClient)
		if magnets {
			d.Capabilities = append(d.Capabilities, "submit_magnet")
		}
		if torrents && !magnets {
			d.Capabilities = append(d.Capabilities, "submit_torrent")
		}
		if magnets || torrents {
			if policy, ok := a.(SubmissionPolicy); ok && policy.RequiresSubmissionOptIn() {
				d.Capabilities = append(d.Capabilities, SubmissionOptIn)
			}
		}
		if _, ok := a.(FolderClient); ok {
			d.Capabilities = append(d.Capabilities, "download_folders")
		}
		if _, ok := a.(CompletedFileReader); ok {
			d.Capabilities = append(d.Capabilities, "download_mapping")
		}
		if _, ok := a.(Observer); ok {
			d.Capabilities = append(d.Capabilities, ObserveCapability)
		}
		if len(d.Capabilities) == 0 {
			return nil, errors.New("acquisition adapter implements no capability")
		}
		r.entries[d.ID] = entry{a, d}
		r.order = append(r.order, d.ID)
	}
	return r, nil
}
func (r *Registry) Get(id string) (Adapter, contract.AcquisitionAdapter, bool) {
	e, ok := r.entries[id]
	return e.driver, clone(e.definition), ok
}
func (r *Registry) Supports(id, capability string) bool {
	return slices.Contains(r.entries[id].definition.Capabilities, capability)
}
func (r *Registry) List() contract.AcquisitionAdapters {
	out := contract.AcquisitionAdapters{Items: make([]contract.AcquisitionAdapter, 0, len(r.order))}
	for _, id := range r.order {
		out.Items = append(out.Items, clone(r.entries[id].definition))
	}
	return out
}

type baseAdapter struct {
	definition contract.AcquisitionAdapter
	httpDriver
}

func (a *baseAdapter) Definition() contract.AcquisitionAdapter { return clone(a.definition) }
func (a *baseAdapter) Validate(Connection) error               { return nil }

type indexerAdapter struct {
	baseAdapter
	protocol string
}
type transmissionAdapter struct{ baseAdapter }
type sabAdapter struct{ baseAdapter }
type nzbgetAdapter struct{ baseAdapter }

func Builtins() []Adapter {
	driver := httpDriver{client: newClient()}
	source := httpDriver{client: sourceClient()}
	base := func(id, name, protocol, example, help string, auth ...string) baseAdapter {
		d := driver
		if id == "torznab" || id == "newznab" || id == TorrentRSS {
			d = source
			if vpnroute.Managed() {
				client := newClient()
				scope := "sources"
				if id == TorrentRSS {
					scope = "feeds"
				}
				client.Transport = vpnroute.Transport(scope, client.Transport)
				d = httpDriver{client: client}
			}
		} else if id == Engine && vpnroute.Managed() {
			client := newClient()
			client.Transport = vpnroute.Transport("torrents", client.Transport)
			d = httpDriver{client: client}
		}
		return baseAdapter{contract.AcquisitionAdapter{ID: id, Name: name, Protocols: []string{protocol}, EndpointExample: example, EndpointHelp: help, EndpointSchemes: []string{"http", "https"}, Authentication: auth}, d}
	}
	return []Adapter{
		&indexerAdapter{base("torznab", "Torznab", "torrent", "https://indexer.example/api", "Full Torznab API endpoint.", "api_key", "none"), "torrent"},
		&indexerAdapter{base("newznab", "Newznab", "usenet", "http://indexer:8080/api", "Full Newznab API endpoint.", "api_key", "none"), "usenet"},
		&qbitAdapter{baseAdapter: base("qbittorrent", "qBittorrent", "torrent", "http://qbittorrent:8080", "Web UI base URL.", "api_key", "username_password"), sessions: map[sessionKey]session{}},
		&transmissionAdapter{base("transmission", "Transmission", "torrent", "http://transmission:9091/transmission/rpc", "Full RPC endpoint.", "none", "username_password")},
		&sabAdapter{base("sabnzbd", "SABnzbd", "usenet", "http://sabnzbd:8080", "Web UI base URL or full API endpoint.", "api_key")},
		&nzbgetAdapter{base("nzbget", "NZBGet", "usenet", "http://nzbget:6789", "Web UI base URL or full JSON-RPC endpoint.", "username_password", "none")},
		&indexerAdapter{base(TorrentRSS, "Torrent RSS", "torrent", "https://feeds.example/releases.rss", "Direct RSS feed. Cask filters titles locally. Use a feed with v1 magnets or same-origin torrent enclosures. API keys use the apikey parameter. Cookies require HTTPS.", "api_key", "cookie", "none"), "torrent"},
		&engineAdapter{base(Engine, "Cask Torrent (optional)", "torrent", "http://torrent:8091", "Separate Cask Torrent service and its access token. Only public, single-video .torrent files are supported. Peer traffic can reveal your IP address.", "api_key")},
		&delugeAdapter{base("deluge", "Deluge", "torrent", "http://deluge:8112", "Web UI base URL. Connect the Web UI to your existing daemon first.", "password")},
	}
}
