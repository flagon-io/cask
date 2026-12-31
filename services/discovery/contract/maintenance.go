package contract

import acquisition "github.com/flagon-io/cask/services/acquisition/contract"

type CheckSchedule struct {
	LibraryReplacements int    `json:"library_replacements,omitempty" minimum:"0" maximum:"20" doc:"Maximum Deluge searches per scheduled check for missing videos explicitly enrolled for recovery in Library. Zero disables these searches."`
	DelugeReplacements  int    `json:"deluge_replacements,omitempty" minimum:"0" maximum:"20" doc:"Maximum new searches per scheduled check when the library video, original download and original Deluge torrent are all missing. Requires restore_torrents. Zero disables new searches."`
	RestoreMovieSets    bool   `json:"restore_movie_sets,omitempty" doc:"Allow scheduled torrent restoration when more than one disc is missing in the original movie folder. Requires restore_torrents."`
	RestoreTorrents     bool   `json:"restore_torrents,omitempty" doc:"On scheduled checks, queue missing original-quality torrent imports for restoration from verified downloads. Includes approved movie requests."`
	Streams             bool   `json:"streams,omitempty" doc:"Inspect streams on verified monitor imports and approved movie imports, including split movie discs, during scheduled checks."`
	Frequency           string `json:"frequency" enum:"manual,daily,weekly"`
	Hour                int    `json:"hour" minimum:"0" maximum:"23" doc:"UTC hour, 0 when manual"`
	Weekday             int    `json:"weekday" minimum:"0" maximum:"6" doc:"Sunday is 0. Use 0 unless weekly."`
}

type ScheduleWrite struct {
	CheckSchedule
	Revision int `json:"revision"`
}

type FileCheckRun struct {
	Finished   string      `json:"finished" format:"date-time"`
	Scheduled  bool        `json:"scheduled"`
	DurationMS int64       `json:"duration_ms" minimum:"0"`
	Report     *FileReport `json:"report,omitempty" doc:"Absent for a scheduled timeout. Partial results are never published."`
}

type FileChecks struct {
	History  []FileCheckRun `json:"history,omitempty" maxItems:"12" doc:"Latest completed checks and scheduled timeouts, newest first."`
	Schedule CheckSchedule  `json:"schedule"`
	Revision int            `json:"revision"`
	Next     string         `json:"next,omitempty" format:"date-time"`
	Last     string         `json:"last,omitempty" format:"date-time"`
	Report   *FileReport    `json:"report,omitempty"`
	Problem  string         `json:"problem,omitempty"`
	Running  bool           `json:"running,omitempty"`
}

type MonitorTarget struct {
	TagRevision int    `json:"tag_revision,omitempty" minimum:"0" doc:"Reviewed tag revision for add_tag, remove_tag and route_tags. Defaults to zero for a never-tagged monitor."`
	ID          string `json:"id" format:"uuid"`
	Revision    int    `json:"revision" minimum:"1"`
}

type ProfileChoice struct {
	Name     string `json:"name" minLength:"1" maxLength:"40"`
	Revision int    `json:"revision" minimum:"1" doc:"Revision of the saved profile list at review time"`
	Future   bool   `json:"future,omitempty" doc:"Target subscriptions only. Changes future episodes without editing existing monitors."`
}

type MonitorConnections struct {
	AlternateClient   *acquisition.ProtocolClient    `json:"alternate_client,omitempty" doc:"Client for indexers using the other protocol. Required only when mixing torrents and Usenet."`
	AdditionalSources []acquisition.SourcePreference `json:"additional_sources,omitempty" maxItems:"11" doc:"Additional pinned indexers in tie-break order."`

	SourceBinding string `json:"source_binding" pattern:"^[a-f0-9]{64}$"`
	ClientBinding string `json:"client_binding" pattern:"^[a-f0-9]{64}$"`
	Future        bool   `json:"future,omitempty" doc:"Apply to future episodes of the reviewed subscriptions only."`
}

type ReleaseChoice struct {
	Original bool         `json:"original,omitempty" doc:"Use the original release date. Mutually exclusive with window."`
	Window   *MovieWindow `json:"window,omitempty" doc:"Require this regional release before searching."`
}

type MetadataSchedule struct {
	Frequency string `json:"frequency" enum:"daily,weekly"`
	Next      string `json:"next" format:"date-time"`
	Last      string `json:"last,omitempty" format:"date-time" doc:"Most recent successful scheduled metadata refresh."`
	Problem   string `json:"problem,omitempty"`
}

type MonitorBatch struct {
	RoutesRevision int                 `json:"routes_revision,omitempty" minimum:"0" doc:"For route_tags only. Use the reviewed quality profile revision. All targets must resolve to a single profile each."`
	Frequency      string              `json:"frequency,omitempty" enum:"manual,daily,weekly" doc:"Required only for schedule_metadata. Manual disables scheduled updates."`
	Tag            string              `json:"tag,omitempty" pattern:"^[a-z0-9][a-z0-9_-]{0,31}$" doc:"Required for add_tag and remove_tag. Optional for route_tags to add this mapped tag before routing."`
	Release        *ReleaseChoice      `json:"release,omitempty" doc:"Required only for the release action. Choose the original release or a regional window."`
	Connections    *MonitorConnections `json:"connections,omitempty" doc:"Required only for the connections action. Rebind searches to a current indexer and compatible download client."`
	Profile        *ProfileChoice      `json:"profile,omitempty" doc:"Required only for the profile action. Copies quality settings without changing connections or import permissions."`
	Action         string              `json:"action" enum:"pause,resume,search,poll,restore,profile,space,retry_imports,connections,try_pack,release,add_tag,remove_tag,route_tags,refresh_movies,schedule_metadata" doc:"Refresh metadata on up to 12 active or paused movie searches using refresh_movies."`
	Targets        []MonitorTarget     `json:"targets" nullable:"false" minItems:"1" maxItems:"100" doc:"Distinct monitor or subscription IDs and the revisions reviewed by the administrator. One stale or ineligible target rejects the entire change."`
}
