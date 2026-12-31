package discovery

import (
	"net/http"
	"strconv"
	"time"

	"github.com/flagon-io/cask/pkg/paging"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) registerMonitors(token string, register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("GET /v1/requests/{id}/episodes", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		limit, err := param(r, "limit", 10, 1, 25)
		query := r.URL.Query().Get("query")
		if err != nil || !(monitorFilter{query: query}).valid() {
			response(w, nil, failure(400, "Invalid episode filter"))
			return
		}
		pager, err := paging.New(w, r, token, a.subject)
		if err != nil {
			response(w, nil, failure(422, err.Error()))
			return
		}
		out, err := s.requestEpisodes(a, r.PathValue("id"), query, limit, pager)
		response(w, out, err)
	})
	register("GET /v1/series/{id}/search-options", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		options, err := s.seriesSearchOptions(r.Context(), id, r.URL.Query().Get("group_id"))
		response(w, options, err)
	})
	register("GET /v1/monitors/local-imports/files", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		out, err := s.localImportFiles(r.Context())
		response(w, out, err)
	})
	register("GET /v1/monitors/local-imports/jobs", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		response(w, s.localImportJobs(), nil)
	})
	register("POST /v1/monitors/local-imports/match", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.LocalImportMatchInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.matchLocalImports(r.Context(), in)
		response(w, out, err)
	})
	register("POST /v1/monitors/local-imports/review", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.LocalImportSelection
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.reviewLocalImports(r.Context(), in)
		response(w, out, err)
	})
	register("PUT /v1/monitors/local-imports", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.LocalImportWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.queueLocalImports(r.Context(), in)
		response(w, out, err)
	})
	register("PUT /v1/monitors/deluge-imports/follow", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.DelugeFollowWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.configureDelugeFollow(r.Context(), in)
		response(w, out, err)
	})
	register("POST /v1/monitors/deluge-imports/scan", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.WantedDelugeScan
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.reviewWantedDeluge(r.Context(), in)
		response(w, out, err)
	})
	register("PUT /v1/monitors/deluge-imports/scan", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.WantedDelugeBatch
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.queueWantedDeluge(r.Context(), in)
		response(w, out, err)
	})
	register("POST /v1/monitors/deluge-imports/review", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.DelugeReview
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.reviewDeluge(r.Context(), in)
		response(w, data, err)
	})
	register("PUT /v1/monitors/deluge-imports", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.DelugeImportBatch
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.queueDeluge(r.Context(), in)
		response(w, data, err)
	})
	register("PUT /v1/monitors/announcements", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.AnnouncementWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.saveAnnouncements(in)
		response(w, data, err)
	})
	register("POST /v1/monitors/naming", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.NamingSelection
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.previewNames(in)
		response(w, data, err)
	})
	register("GET /v1/collections/{id}", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		data, err := s.collection(r.Context(), id)
		response(w, data, err)
	})
	register("POST /v1/collections/{id}/requests", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		var in contract.CollectionSelection
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.requestCollection(r.Context(), a, id, in)
		response(w, data, err)
	})
	register("GET /v1/series/{id}/seasons/{season}", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		number, err := strconv.Atoi(r.PathValue("season"))
		if err != nil {
			response(w, nil, failure(400, "Invalid season"))
			return
		}
		data, err := s.season(r.Context(), id, number)
		if err == nil && a.admin {
			markDailyReviews(id, data)
		}
		if err == nil && r.URL.Query().Get("coverage") == "true" {
			s.coverSeason(r.Context(), id, &data)
			if a.admin && canViewCatalog(r.Context()) {
				s.markTrackedEpisodes(id, &data)
			}
		}
		response(w, data, err)
	})
	register("GET /v1/fulfillment-history", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		limit, err := param(r, "limit", 10, 1, 25)
		query, failures := r.URL.Query().Get("query"), r.URL.Query().Get("failures")
		if err != nil || !(monitorFilter{query: query}).valid() || failures != "" && failures != "true" && failures != "false" {
			response(w, nil, failure(400, "Invalid history filter"))
			return
		}
		pager, err := paging.New(w, r, token, a.subject)
		if err != nil {
			response(w, nil, failure(422, err.Error()))
			return
		}
		response(w, s.fulfillmentHistory(query, failures == "true", limit, pager), nil)
	})
	register("GET /v1/skipped-releases", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		limit, err := param(r, "limit", 10, 1, 25)
		query := r.URL.Query().Get("query")
		if err != nil || !(monitorFilter{query: query}).valid() {
			response(w, nil, failure(400, "Invalid skipped release filter"))
			return
		}
		pager, err := paging.New(w, r, token, a.subject)
		if err != nil {
			response(w, nil, failure(422, err.Error()))
			return
		}
		response(w, s.skippedReleases(query, limit, pager), nil)
	})
	register("PUT /v1/skipped-releases/{id}/allow", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.AllowSkipWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.allowRetiredRelease(r.PathValue("id"), in)
		response(w, v, err)
	})
	register("GET /v1/monitors", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		offset, e := param(r, "offset", 0, 0, maxRequests)
		limit, e2 := param(r, "limit", 50, 1, 100)
		q := r.URL.Query()
		filters := monitorFilter{tag: q.Get("tag"), kind: q.Get("kind"), status: q.Get("status"), query: q.Get("query")}
		if !filters.valid() {
			response(w, nil, failure(400, "Invalid monitor filter"))
			return
		}
		if e != nil || e2 != nil {
			response(w, nil, failure(400, "Invalid page"))
			return
		}
		pager, err := paging.New(w, r, token, a.subject)
		if err != nil {
			response(w, nil, failure(422, err.Error()))
			return
		}
		response(w, s.monitorWindow(offset, limit, filters, pager), nil)
	})
	register("PUT /v1/monitors/file-checks/schedule", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ScheduleWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.setSchedule(in, time.Now().UTC())
		response(w, data, err)
	})
	register("POST /v1/monitors/library-upgrades/review", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.LibraryUpgradeReview
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		review, err := s.inspectLibraryVideos(r.Context(), in.Targets)
		response(w, review.report, err)
	})
	register("PUT /v1/monitors/library-upgrades", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.LibraryUpgradeBatch
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.adoptLibraryVideos(r.Context(), in)
		response(w, data, err)
	})
	register("POST /v1/monitors/upgrades/review", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.UpgradeReview
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		report, _, err := s.inspectBatch(r.Context(), in.Targets)
		response(w, report, err)
	})
	register("PUT /v1/monitors/upgrades", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.UpgradeBatch
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.adoptBatch(r.Context(), in)
		response(w, data, err)
	})
	register("POST /v1/monitors/batch", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MonitorBatch
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.batchMonitors(r.Context(), in)
		response(w, data, err)
	})
	register("POST /v1/monitors/check-streams", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		data, err := s.inspectNow(r.Context())
		response(w, data, err)
	})
	register("POST /v1/monitors/check-files", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		data, err := s.checkFiles(r.Context())
		response(w, data, err)
	})
	register("POST /v1/monitors/sonarr-episodes", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.SonarrMonitorSelection
		if err := decodeLimit(w, r, &in, 65536); err != nil {
			response(w, nil, err)
			return
		}
		result, err := s.stageSonarrEpisodes(r.Context(), in)
		response(w, result, err)
	})
	register("POST /v1/monitors/manager-selection", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.ManagerSelection
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		result, err := s.stageWanted(r.Context(), in)
		response(w, result, err)
	})
	register("POST /v1/monitors/movie-selection", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MovieMonitorSelection
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		result, err := s.monitorMovies(r.Context(), in)
		response(w, result, err)
	})
	register("POST /v1/monitors/preview", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MonitorInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		preview, err := s.previewMonitor(r.Context(), in)
		response(w, preview, err)
	})
	register("POST /v1/monitors", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MonitorInput
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.addMonitorsAs(r.Context(), in, a)
		response(w, data, err)
	})
	register("GET /v1/monitors/{id}/pack/replacement", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		v, err := s.packReplacement(r.PathValue("id"))
		response(w, v, err)
	})
	register("PUT /v1/monitors/{id}/pack/replacement", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.PackReplacementWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		v, err := s.replacePack(r.Context(), r.PathValue("id"), in)
		response(w, v, err)
	})
	register("GET /v1/monitors/{id}/pack", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		season, err := param(r, "season", 0, 1, 999)
		if err != nil {
			response(w, nil, failure(400, "Invalid pack season"))
			return
		}
		data, err := s.packOptions(r.Context(), r.PathValue("id"), season)
		response(w, data, err)
	})
	register("PUT /v1/monitors/{id}/pack", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.PackWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.extendPack(r.Context(), r.PathValue("id"), in)
		response(w, data, err)
	})
	register("GET /v1/monitors/{id}/streams", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		data, err := s.importStreams(r.Context(), r.PathValue("id"))
		response(w, data, err)
	})
	register("GET /v1/monitors/{id}/versions", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		data, err := s.versions(r.Context(), r.PathValue("id"))
		response(w, data, err)
	})
	register("PUT /v1/monitors/{id}/versions", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.VersionWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.changeVersion(r.Context(), r.PathValue("id"), in)
		response(w, data, err)
	})
	register("GET /v1/monitors/{id}/folder", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		data, err := s.monitorFolder(r.PathValue("id"))
		response(w, data, err)
	})
	register("PUT /v1/monitors/{id}/folder", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MovieFolderWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.repairMonitorFolder(r.Context(), r.PathValue("id"), in)
		response(w, data, err)
	})
	register("PUT /v1/monitors/{id}/rule", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MonitorRuleWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.editMonitor(r.Context(), r.PathValue("id"), in)
		response(w, data, err)
	})
	register("PUT /v1/monitors/{id}", true, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.MonitorWrite
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		data, err := s.changeMonitor(r.PathValue("id"), in)
		response(w, data, err)
	})
}
