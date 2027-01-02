package discovery

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/pkg/medianame"
	acquisition "github.com/flagon-io/cask/services/acquisition/contract"
	"github.com/flagon-io/cask/services/discovery/contract"
)

func (s *Service) ConnectAcquisition(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid acquisition connection")
	}
	s.acquisition = u.JoinPath("v1", "movie")
	return nil
}

var movieYear = regexp.MustCompile(`^[12][0-9]{3}$`)

func validQuality(q string) bool { return medianame.ValidResolution(q) }
func validSelection(v acquisition.MovieSelection) bool {
	return validQuality(v.Quality) && ident.ValidV7(v.ClientID) && v.ClientRevision > 0 && validBinding.MatchString(v.ReleaseID)
}
func validSearchTitle(kind, title string) bool {
	return title == "" || kind == "series" && strings.TrimSpace(title) == title && utf8.RuneCountInString(title) <= 150 && strings.IndexFunc(title, unicode.IsControl) < 0 && strings.IndexFunc(title, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

func indexerTitle(m contract.Media) string {
	if m.Kind == "series" && m.SearchTitle != "" {
		return m.SearchTitle
	}
	return m.Title
}

// Pin alternate names to provider identity even if an applied profile
// normally permits untagged releases. Never mutate the saved profile.
func searchWithRule(r contract.Request, quality string, rule *acquisition.MovieRule) acquisition.MovieSearch {
	q := movieSearch(r, quality)
	if span := r.Media.PackSpan; span != nil {
		q.PackFirstSeason, q.PackLastSeason = span.First, span.Last
		q.PackSeasons = span.Listed
		q.BoxEpisodeCounts = span.BoxEpisodeCounts
	}
	if r.Media.AbsoluteStart > 0 {
		q.AbsolutePackStart = r.Media.AbsolutePackStart
		if len(r.Media.BatchEpisodes) > 0 {
			q.MappedBatch = true
			q.AbsolutePackStart = packFirst(r.Media)
		}
		q.AbsoluteEnd = r.Media.AbsolutePackEnd
		q.Absolute = absoluteNumber(r.Media)
	}
	if r.Media.Daily && !numberedDaily(r.Media) {
		q.AirDate = r.Media.ReleaseDate
		q.DailyPart = r.Media.DailyPart
		q.DailyTitle = r.Media.DailyTitle
	}
	if rule != nil && r.Media.SearchTitle != "" {
		strict := *rule
		strict.RequireTMDB = true
		rule = &strict
	}
	q.Rule = rule
	return q
}

func movieSearch(r contract.Request, quality string) acquisition.MovieSearch {
	return acquisition.MovieSearch{MovieEdition: r.Media.MovieEdition, EpisodeEnd: r.Media.EpisodeEnd, Season: r.Media.SeasonNumber, Episode: r.Media.EpisodeNumber, TMDBID: r.Media.TMDBID, Title: indexerTitle(r.Media), Year: r.Media.Year, Quality: quality, RequestID: r.ID}
}
func (s *Service) movieLocked(id string) (contract.Request, error) {
	for _, r := range s.state.Requests {
		if r.ID != id {
			continue
		}
		if r.Status != "approved" || r.Media.Kind != "movie" || !movieYear.MatchString(r.Media.Year) {
			return contract.Request{}, failure(409, "Choose an approved movie with a known release year")
		}
		if j, ok := s.state.Jobs[id]; ok && (j.ReacquireFolder != 0 || !j.Display.Native || j.Display.Status != "blocked") {
			return contract.Request{}, failure(409, "This request already has a fulfillment job")
		}
		if monitorsTitle(s.state, r.Media) {
			return contract.Request{}, failure(409, "This title is managed in Monitored")
		}
		if getRoute(s.state, "movie").Enabled {
			return contract.Request{}, failure(409, "Movie delegation is enabled")
		}
		return r, nil
	}
	return contract.Request{}, failure(404, "Request not found")
}
func (s *Service) previewMovie(ctx context.Context, id, quality string) (acquisition.MovieOptions, error) {
	var opts acquisition.MovieOptions
	if !validQuality(quality) {
		return opts, failure(400, "Choose a valid resolution")
	}
	s.mu.Lock()
	r, err := s.movieLocked(id)
	replacement := s.state.Jobs[id].requestFileRecorded()
	if replacement {
		r, _, err = s.recordedMovieLocked(id)
	}
	s.mu.Unlock()
	if replacement && err == nil {
		review, e := s.requestFile(id)
		if e != nil || !review.CanReacquire {
			return opts, failure(409, "Check the original movie and download before selecting a replacement.")
		}
	}
	if err != nil {
		return opts, err
	}
	if !matchesRequestQuality(r.RequestQuality, quality) {
		return opts, qualityConflict()
	}
	in := acquisition.MovieDispatch{Search: movieSearch(r, quality)}
	s.applySkips(&in.Search, r.Media)
	if s.catalog == nil || s.acquisition == nil || s.catalog.callDelegation(ctx, s.catalog.delegationClient, s.acquisition.JoinPath("preview"), "POST", in, &opts) != nil {
		return opts, failure(503, "Could not search for releases")
	}
	return opts, nil
}

func (s *Service) queueMovie(id string, selection acquisition.MovieSelection, revision int) (contract.Request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !validSelection(selection) {
		return contract.Request{}, failure(400, "Select a release and download client")
	}
	old := s.state.Jobs[id]
	if old.Selection != nil && *old.Selection == selection && revision < old.Display.Revision {
		for _, r := range s.state.Requests {
			if r.ID == id && r.Status == "approved" {
				return s.withFulfillmentLocked(r), nil
			}
		}
	}
	if old.Display.Revision != revision {
		return contract.Request{}, failure(412, "Refresh the request before choosing a release")
	}
	r, err := s.movieLocked(id)
	if err != nil {
		return contract.Request{}, err
	}
	if !matchesRequestQuality(r.RequestQuality, selection.Quality) {
		return contract.Request{}, qualityConflict()
	}
	j, err := newJob(contract.FulfillmentRoute{Kind: "movie"})
	if err != nil {
		return contract.Request{}, err
	}
	j.Selection = &selection
	j.Display.Native = true
	j.Display.Revision = revision + 1
	j.Display.Message = "Waiting to check the selected " + selection.Quality + " release"
	next := s.state
	putJob(&next, id, j)
	if err := s.commit(next); err != nil {
		return contract.Request{}, err
	}
	return s.withFulfillmentLocked(r), nil
}

func (s *Service) dispatchMovie(ctx context.Context, r contract.Request, j fulfillmentJob) error {
	out := acquisition.MovieResult{Status: "blocked", Message: "Could not verify connected libraries. Check connections and try again."}
	if s.catalog != nil && s.acquisition != nil {
		call := s.catalog.callDelegation
		client := s.catalog.delegationClient
		in := acquisition.MovieDispatch{DispatchID: j.DispatchID, Search: searchWithRule(r, j.Selection.Quality, j.Rule), Selection: *j.Selection}
		in.Search.SeasonPack = j.PackGroup != ""
		in.Search.WaitedMinutes = j.waitedMinutes(time.Now())
		s.applySkips(&in.Search, r.Media)
		if j.ReconcileAttempts > 0 {
			// A claimed dispatch may already have reached the client. Never
			// repeat the search or submission, even if the receipt is absent.
			var receipt acquisition.MovieResult
			err := call(ctx, client, s.acquisition.JoinPath("receipt"), "POST", in, &receipt)
			confirmed := receipt.Status == "submitted" && receipt.Hash != "" && receipt.ReviewHash == ""
			if err != nil || (!confirmed && !j.reviewableReceipt(receipt)) || receipt.DispatchID != j.DispatchID || j.DispatchID == "" || !validBinding.MatchString(receipt.ClientBinding) || j.Rule != nil && j.Rule.ClientFor(j.Usenet) != receipt.ClientBinding {
				return s.awaitReceipt(r.ID, j)
			}
			out = receipt
		} else if s.sharedOffline(j) {
			out.Message = "Shared storage is offline. Check the download and media mounts before retrying."
		} else {
			switch s.monitorAvailability(ctx, r.Media, j) {
			case "link_changed":
				_, err := s.holdEpisode(r, j, r.Media, time.Now(), "blocked", "Cannot verify the linked library item. Review the match in Library before retrying.", 0)
				return err
			case "changed":
				out.Message = "Original import changed. Review the library before retrying."
			case "managed", "on_server":
				out.Message = "A connected library or manager already has this title."
			case "no_match":
				if j.ReacquireFolder == 0 && j.Installed != nil && len(j.Versions) >= backupLimit {
					out.Message = backupsFull
					break
				}
				if reason := s.submissionSpace(r.ID, j); reason != "" {
					return s.holdForSpace(r.ID, j, "queued", reason)
				}
				if j.ReacquireFolder == 0 && j.Installed != nil && !j.Installed.File.CanUpgrade(s.roots.library) {
					out.Message = "Cannot verify a safe atomic swap in the installed file's folder. Check storage and the original file before retrying."
					break
				}
				var episodes []contract.Episode
				if r.Media.Kind == "series" {
					now := time.Now().UTC()
					season, wait, err := s.verifyEpisodeSchedule(ctx, r, j, now)
					if wait || err != nil {
						return err
					}
					if j.PackGroup != "" {
						if wait, err := s.verifyPackSchedule(ctx, r, j, &season, now); wait || err != nil {
							return err
						}
					}
					episodes = season.Episodes
				} else if j.Rule != nil {
					if wait, err := s.checkMovieSchedule(ctx, r, j, time.Now().UTC()); wait || err != nil {
						return err
					}
				}
				if err := s.attachBoxTitles(ctx, &in.Search, r.Media, episodes); err != nil {
					out.Message = "Review the episode titles in this pack before submitting."
					break
				}
				if err := s.attachOriginalLanguage(ctx, &in.Search, r.Media); err != nil {
					out.Message = "Cannot verify the original language. Check TMDB or choose another profile."
					break
				}
				attachSeasonCount(&in.Search, episodes)
				s.attachRuntime(ctx, &in.Search, r.Media, episodes)
				if j.ReacquireFolder != 0 && j.Published.Library.VacantFolder(s.roots.library) != j.ReacquireFolder {
					out.Message = "The original folder changed or a video appeared before submission. Check the library."
					break
				}
				if j.LostTorrent != nil && !s.delugeAbsent(ctx, *j.LostTorrent) {
					out.Message = "Could not confirm the original torrent is absent. Review Deluge before retrying."
					break
				}
				if (!j.Independent || j.LostTorrent != nil) && j.ReacquireFolder != 0 {
					root := s.roots.downloads
					if j.Published.Usenet {
						root = s.usenetRoot()
					}
					if j.Published.Download.DownloadHealth(root) != "missing" {
						out.Message = "Original download changed. Check storage before choosing another release."
						break
					}
				}
				var result acquisition.MovieResult
				err := call(ctx, client, s.acquisition.JoinPath("submit"), "POST", in, &result)
				if err == nil && result.Status == "skipped_mirror" && j.Rule != nil && j.Usenet && j.DispatchID != "" &&
					len(in.Search.SkipKeys)+len(in.Search.SkippedPacks) > 0 && result.Hash == "" && result.ClientBinding == "" && result.DispatchID == "" && result.ReviewHash == "" && result.QueryRetryAt == "" {
					j.discardPreview()
					j.NextAttempt = time.Time{}
					_, err := s.saveImport(r.ID, &j, "monitoring", "Renamed copy of a skipped NZB detected. Checking for another release.")
					return err
				}
				// The worker may retry only an explicit pre-submission hold. A
				// transport failure or contradictory receipt requires manual review.
				if err == nil && result.Status == "deferred" && j.Rule != nil && result.Hash == "" && result.ClientBinding == "" {
					if until, ok := retryDeadline(result.QueryRetryAt); ok {
						j.NextAttempt = until
						if j.Display.Attempts > 0 {
							j.Display.Attempts--
						}
						_, err := s.saveImport(r.ID, &j, "queued", "Source query limit reached. The selected release will be checked again before submission.")
						return err
					}
				}
				if err != nil || result.Status == "submitted" && j.Rule != nil && j.Rule.AlternateClient != nil && (result.ClientBinding != j.Rule.ClientFor(j.Usenet) || result.Hash == "") || (result.Status != "blocked" && result.Status != "submitted" && result.Status != "needs_review") {
					return s.awaitReceipt(r.ID, j)
				}
				out = result
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Jobs[r.ID].Display.Revision != j.Display.Revision {
		return nil
	}
	if j.reviewableReceipt(out) && out.DispatchID == j.DispatchID {
		j.ReviewDispatch = j.DispatchID
		out.Message = "The client did not confirm this torrent. Check its queue before following the transfer."
	}
	return s.finishDispatchLocked(r, j, out)
}

func (s *Service) finishDispatchLocked(r contract.Request, j fulfillmentJob, out acquisition.MovieResult) error {
	j.NextAttempt = time.Time{}
	updateJob(&j, out.Status, out.Message)
	j.Hash = out.Hash
	j.ClientBinding = out.ClientBinding
	j.Display.PreviewID = out.PreviewID
	if out.Status == "submitted" && (j.Rule != nil && j.Rule.CopyToLibrary || j.ReacquireFolder != 0) && out.Hash != "" {
		if !j.conversion() {
			j.ImportMode = "copy"
		}
		j.AutoCopy = j.Rule != nil && j.ReacquireFolder == 0
		j.NextAttempt = time.Time{}
		updateJob(&j, "waiting", "Waiting for the client to finish downloading")
	}
	next := s.state
	putJob(&next, r.ID, j)
	if out.Status == "submitted" && j.PackGroup != "" && j.Hash != "" {
		// A manual search or a feed can beat the shared retry deadline.
		// Wake only aired peers to check their own dates and inventory before
		// joining the confirmed transfer. Never copy the owner's approval.
		now := time.Now().UTC()
		for _, m := range next.Monitors {
			peer := next.Jobs[m.ID]
			if peer.PackGroup == j.PackGroup && peer.Display.Status == "monitoring" && peer.Selection == nil &&
				peer.NextAttempt.After(now) && released(m.Media, now) {
				peer.NextAttempt = time.Time{}
				updateJob(&peer, "monitoring", "Checking the confirmed season pack")
				next.Jobs[m.ID] = peer
			}
		}
	}
	return s.commit(next)
}

func (s *Service) awaitReceipt(id string, j fulfillmentJob) error {
	status, message := "needs_review", "Submission could not be confirmed. Check the download client."
	j.NextAttempt = time.Time{}
	if j.DispatchID != "" && j.ReconcileAttempts < maxReconcileAttempts {
		status, message = "dispatching", "Waiting for a submission receipt. No new download will be sent."
		j.NextAttempt = time.Now().UTC().Add((2 * time.Second << j.ReconcileAttempts) + time.Duration(rand.IntN(1000))*time.Millisecond)
	}
	_, err := s.saveImport(id, &j, status, message)
	return err
}
