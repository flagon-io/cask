package catalog

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

var safePlayerID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Only publish explicitly viewer-facing URLs. The server authenticates the viewer itself.
func player(src SourceConfig, server, id string) []contract.PlayerLink {
	if !safePlayerID.MatchString(id) || !safePlayerID.MatchString(server) {
		return nil
	}
	var target string
	switch src.Kind {
	case "plex":
		target = "https://app.plex.tv/desktop#!/server/" + server + "/details?key=%2Flibrary%2Fmetadata%2F" + id
	case "jellyfin", "emby":
		if src.PlayerURL == "" {
			return nil
		}
		base, err := url.Parse(src.PlayerURL)
		if err != nil {
			return nil
		}
		route := "details"
		if src.Kind == "emby" {
			route = "item"
		}
		target = base.JoinPath("web", "index.html").String() + "#!/" + route + "?id=" + id + "&context=home&serverId=" + server
	default:
		return nil
	}
	return []contract.PlayerLink{{ServerID: server, RecordID: id, SourceID: src.ID, Name: src.Name, Kind: src.Kind, URL: target}}
}

func episodePlayer(cfg Config, link contract.PlayerLink, id string) (contract.PlayerLink, bool) {
	for _, src := range cfg.Sources {
		if src.ID == link.SourceID && src.Kind == link.Kind {
			if src.Kind == "plex" && !plexKey.MatchString(id) {
				break
			}
			if links := player(src, link.ServerID, id); len(links) == 1 {
				return links[0], true
			}
		}
	}
	return contract.PlayerLink{}, false
}

func (s *Service) attachPlayers(ctx context.Context, cfg Config, items []contract.Item) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	type identity struct {
		kind string
		tmdb string
	}
	type match struct {
		link contract.PlayerLink
		tvdb int
	}
	links := map[identity][]match{}
	for _, src := range cfg.Sources {
		if src.Kind != "plex" && src.PlayerURL == "" {
			continue
		}
		var server string
		lookedUp := false
		for i := range items {
			item := &items[i]
			if item.SourceID != src.ID {
				continue
			}
			if len(item.Players) == 0 {
				if !lookedUp {
					lookedUp = true
					base, _ := url.Parse(src.URL)
					if src.Kind == "plex" {
						var v struct {
							MediaContainer struct{ MachineIdentifier string }
						}
						if serverGET(ctx, s.client, src, base.JoinPath("identity"), nil, &v) == nil {
							server = v.MediaContainer.MachineIdentifier
						}
					} else {
						var v struct{ ID string }
						if serverGET(ctx, s.client, src, mediaBrowserBase(base, src.Kind).JoinPath("System", "Info", "Public"), nil, &v) == nil {
							server = v.ID
						}
					}
				}
				item.Players = player(src, server, item.SourceRecordID)
			}
			if len(item.Players) > 0 {
				item.Players[0].MovieEditions = item.MovieEditions
			}
			if len(item.Players) == 0 || playerIdentity(*item) == "" {
				continue
			}
			k := identity{item.Kind, playerIdentity(*item)}
			list := links[k]
			// Keep one destination per distinct cut on a server, plus at
			// most one unlabelled record. Preserve the first link for series.
			duplicate := false
			for j := len(list) - 1; j >= 0 && list[j].link.SourceID == src.ID; j-- {
				if slices.Equal(list[j].link.MovieEditions, item.MovieEditions) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				links[k] = append(list, match{item.Players[0], item.TVDBID})
			}
		}
	}
	for i := range items {
		item := &items[i]
		for _, v := range links[identity{item.Kind, playerIdentity(*item)}] {
			if v.link.SourceID == item.SourceID && slices.Equal(v.link.MovieEditions, item.MovieEditions) || (v.tvdb != 0 && item.TVDBID != 0 && item.TVDBID != v.tvdb) {
				continue
			}
			item.Players = append(item.Players, v.link)
		}
	}
}
