package catalog

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Episode probes only run for a matching series in a fresh acquisition check.
// Cached browsing never fans out to a request for every show in the library.
// nil means unverified. An empty map means a completed, empty episode list.
func (s *Service) probeEpisodes(ctx context.Context, cfg Config, data snapshot, q contract.AvailabilityQuery) {
	want := map[int]bool{}
	tv := map[int]bool{}
	for _, v := range q.Items {
		if v.Episode == 0 {
			continue
		}
		want[v.TMDBID] = true
		if v.TVDBID > 0 {
			tv[v.TVDBID] = true
		}
	}
	s.probeSeriesEpisodes(ctx, cfg, data, want, tv)
}

func (s *Service) probeSeriesEpisodes(ctx context.Context, cfg Config, data snapshot, want, tv map[int]bool) {
	if len(want) == 0 {
		return
	}
	byID := map[string]SourceConfig{}
	for _, src := range cfg.Sources {
		byID[src.ID] = src
	}
	for i := range data.items {
		item := &data.items[i]
		if item.Kind != "series" || (!want[item.TMDBID] && !tv[item.TVDBID]) || ctx.Err() != nil {
			continue
		}
		src := byID[item.SourceID]
		switch src.Kind {
		case "plex", "jellyfin", "emby":
			item.EpisodeLinks = make(map[[2]int]string)
			item.IndexedEpisodes = s.indexEpisodes(ctx, src, item.SourceRecordID, item.FileCount, item.EpisodeLinks)
		}
	}
}

type serverEpisode struct {
	ID          string `json:"Id"`
	RatingKey   string `json:"ratingKey"`
	Type        string `json:"Type"`
	Location    string `json:"LocationType"`
	Missing     bool   `json:"IsMissing"`
	Placeholder bool   `json:"IsPlaceHolder"`
	Season      *int   `json:"ParentIndexNumber"`
	Episode     *int   `json:"IndexNumber"`
	End         *int   `json:"IndexNumberEnd"`
	PlexSeason  *int   `json:"parentIndex"`
	PlexEpisode *int   `json:"index"`
}
type episodePage struct {
	Items     []serverEpisode `json:"Items"`
	Total     *int            `json:"TotalRecordCount"`
	Start     *int            `json:"StartIndex"`
	Container *struct {
		Size    *int            `json:"size"`
		Offset  *int            `json:"offset"`
		Total   *int            `json:"totalSize"`
		Records []serverEpisode `json:"Metadata"`
	} `json:"MediaContainer"`
}

func mediaBrowserBase(base *url.URL, kind string) *url.URL {
	if kind == "emby" && !strings.HasSuffix(strings.ToLower(strings.TrimRight(base.Path, "/")), "/emby") {
		return base.JoinPath("emby")
	}
	return base
}
func (s *Service) listEpisodes(ctx context.Context, src SourceConfig, id string, leafCount *int) map[[2]int]bool {
	return s.indexEpisodes(ctx, src, id, leafCount, nil)
}

func (s *Service) indexEpisodes(ctx context.Context, src SourceConfig, id string, leafCount *int, ids map[[2]int]string) map[[2]int]bool {
	if src.Kind == "jellyfin" && !jellyfinID.MatchString(id) || src.Kind != "jellyfin" && !plexKey.MatchString(id) {
		return nil
	}
	base, err := url.Parse(src.URL)
	if err != nil {
		return nil
	}
	plex := src.Kind == "plex"
	target := mediaBrowserBase(base, src.Kind).JoinPath("Shows", id, "Episodes")
	if plex {
		target = base.JoinPath("library", "metadata", id, "allLeaves")
	}
	found := map[[2]int]bool{}
	seen := map[string]bool{}
	offset, total := 0, -1
	for range maxServerPages {
		if !plex {
			target.RawQuery = url.Values{"StartIndex": {strconv.Itoa(offset)}, "Limit": {strconv.Itoa(serverPageSize)}, "EnableImages": {"false"}, "EnableUserData": {"false"}, "EnableTotalRecordCount": {"true"}, "IsMissing": {"false"}}.Encode()
		}
		var raw episodePage
		if serverGET(ctx, s.client, src, target, &offset, &raw) != nil {
			return nil
		}
		if plex {
			c := raw.Container
			if c == nil || c.Size == nil || *c.Size != len(c.Records) {
				return nil
			}
			raw.Start, raw.Total, raw.Items = c.Offset, c.Total, c.Records
		} else if raw.Items == nil || raw.Total == nil {
			return nil
		}
		if raw.Start != nil && *raw.Start != offset || offset+len(raw.Items) > maxRecords {
			return nil
		}
		if raw.Total != nil {
			if total >= 0 && total != *raw.Total || *raw.Total > maxRecords || *raw.Total < offset+len(raw.Items) {
				return nil
			}
			total = *raw.Total
		}
		for _, ep := range raw.Items {
			if plex {
				ep.ID, ep.Season, ep.Episode = ep.RatingKey, ep.PlexSeason, ep.PlexEpisode
			}
			if ep.ID == "" || seen[ep.ID] || !strings.EqualFold(ep.Type, "Episode") {
				return nil
			}
			seen[ep.ID] = true
			if strings.EqualFold(ep.Location, "Virtual") || ep.Missing || ep.Placeholder {
				continue
			}
			if ep.Season == nil || ep.Episode == nil || *ep.Season < 0 || *ep.Episode < 0 {
				return nil
			}
			end := *ep.Episode
			if ep.End != nil {
				end = *ep.End
			}
			if end < *ep.Episode || end > 9999 || end-*ep.Episode > 100 {
				return nil
			}
			for n := *ep.Episode; n <= end; n++ {
				key := [2]int{*ep.Season, n}
				if ids != nil {
					if found[key] {
						ids[key] = ""
					} else {
						ids[key] = ep.ID
					}
				}
				found[key] = true
			}
			if len(found) > maxRecords {
				return nil
			}
		}
		offset += len(raw.Items)
		if offset == total || total < 0 && len(raw.Items) < serverPageSize {
			// Some Plex servers omit totalSize. Require independent evidence
			// of completeness before treating any missing episode as absent.
			if plex && (leafCount == nil && total < 0 || leafCount != nil && *leafCount != offset) {
				return nil
			}
			return found
		}
		if len(raw.Items) == 0 {
			return nil
		}
	}
	return nil
}
