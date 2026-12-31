package acquisition

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) ConnectCollectionCatalog(base string) error {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid collection catalog address")
	}
	s.catalogTarget = u.JoinPath("v1", "collections", "target")
	return nil
}

func (s *Service) shelfTarget(ctx context.Context, token string, in contract.ShelfSearch) (catalog.ShelfTarget, error) {
	var out catalog.ShelfTarget
	if s.catalogTarget == nil {
		return out, fail(503, "Collection checks are unavailable.")
	}
	u := *s.catalogTarget
	u.RawQuery = url.Values{"kind": {in.Kind}, "revision": {strconv.FormatInt(in.Revision, 10)}, "watch": {strconv.Itoa(in.Watch)}, "issue": {strconv.Itoa(in.Issue)}}.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Cask-Admin", "true")
	client := &http.Client{Timeout: 11 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return out, fail(503, "Could not check collection availability.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 2048)).Decode(&out) != nil || out.Title == "" || out.ProviderID == "" {
		return out, fail(409, "Review the watch and rescan the shelf before continuing.")
	}
	return out, nil
}

func shelfWords(text string) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	return strings.Join(words, " ")
}

// Only a chosen title from one enabled source may be confirmed. The
// provider identity belongs to the watch. A label match is not evidence
// of the contents, which have to pass an independent inbox review.
func (s *Service) searchShelf(parent context.Context, token string, in contract.ShelfSearch) (contract.ShelfSearchResult, error) {
	out := contract.ShelfSearchResult{Status: "preview", Items: []contract.ShelfCandidate{}}
	changed := fail(409, "The release or configuration changed. Review the search again.")
	if !ident.ValidV7(in.SourceID) || !ident.ValidV7(in.ClientID) || in.Selection != "" && !receiptKey.MatchString(in.Selection) {
		return out, fail(422, "Invalid collection selection.")
	}
	source, ok := s.connection(in.SourceID)
	client, enabled := s.connection(in.ClientID)
	if !ok || !enabled || !source.Enabled || client.Kind != "deluge" || !s.canSubmit(client) {
		return out, changed
	}
	driver, _, _ := s.registry.Get(source.Kind)
	searcher, canSearch := driver.(adapter.Searcher)
	reader, canRead := driver.(adapter.TorrentSource)
	dd, _, _ := s.registry.Get(client.Kind)
	downloader, canDownload := dd.(adapter.TorrentClient)
	if !canSearch || !canRead || !canDownload || source.Kind != "torznab" && source.Kind != adapter.TorrentRSS {
		return out, changed
	}
	ctx, cancel := context.WithTimeout(parent, 43*time.Second)
	defer cancel()
	target, err := s.shelfTarget(ctx, token, in)
	if err != nil {
		return out, err
	}
	if in.Completed {
		return s.reviewCompleted(ctx, token, in, target, client)
	}
	words := shelfWords(target.Title)
	if words == "" {
		return out, changed
	}
	searchCtx, stop := context.WithTimeout(ctx, source.readTimeout())
	page, err := s.queryIndexer(searchCtx, source, searcher, manualQuery, indexerRequest{text: target.Title, limit: 25})
	stop()
	if err != nil {
		return out, fail(503, "Could not search the selected indexer.")
	}
	var selected adapter.Release
	seen := map[string]bool{}
	for _, r := range page.Items[:min(25, len(page.Items))] {
		title := adapter.CleanTitle(source.driverConnection(), r.Title)
		if r.Protocol != "torrent" || r.TorrentURL == "" || r.SizeBytes == nil || *r.SizeBytes <= 0 || *r.SizeBytes > 8<<30 || len(r.InfoHash) != 40 || seen[r.InfoHash] ||
			adapter.MagnetHash("magnet:?xt=urn:btih:"+r.InfoHash) != r.InfoHash || !strings.Contains(" "+shelfWords(title)+" ", " "+words+" ") {
			continue
		}
		seen[r.InfoHash] = true
		key, _ := json.Marshal([]any{in.Kind, in.Watch, in.Revision, in.Issue, target, client.binding(), source.binding(), r.InfoHash, title, *r.SizeBytes})
		id := adapter.OpaqueID("shelf", string(key))
		if in.Selection == id {
			selected = r
		}
		out.Items = append(out.Items, contract.ShelfCandidate{Title: title, Bytes: *r.SizeBytes, Selection: id})
	}
	if in.Selection == "" {
		return out, nil
	}
	if selected.InfoHash == "" {
		return out, changed
	}
	out.Items = []contract.ShelfCandidate{}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	again, ok := s.connection(source.ID)
	current, ready := s.connection(client.ID)
	if !ok || !ready || again.binding() != source.binding() || current.binding() != client.binding() || !again.Enabled || !s.canSubmit(current) {
		return out, changed
	}
	// Persist a reservation before external submission. Bind retries across
	// restart to the same edition, client and swarm, even after a rename.
	dispatch := contract.MovieDispatch{Search: contract.MovieSearch{RequestID: "shelf/" + in.Kind + "/" + target.ProviderID}, Selection: contract.MovieSelection{ClientID: client.ID, ClientRevision: client.Revision, ReleaseID: selected.InfoHash}}
	for _, receipt := range s.receipts {
		if receipt.Identity == receiptIdentity(dispatch) {
			dispatch.DispatchID = receipt.ID
			prior, _ := s.receiptLocked(dispatch)
			out.Status = prior.Status
			return out, nil
		}
	}
	if err := s.cooldown(source); err != nil {
		return out, err
	}
	fileCtx, finish := context.WithTimeout(ctx, sourceTimeout)
	file, err := reader.FetchTorrent(fileCtx, source.driverConnection(), selected.TorrentURL, selected.InfoHash, *selected.SizeBytes)
	s.observeSource(fileCtx, source, sourceDownload, err)
	finish()
	if err != nil || !file.ShelfFiles(in.Kind, target.Lossless) {
		return out, fail(409, "The torrent failed verification or contains unsupported files.")
	}
	fresh, err := s.shelfTarget(ctx, token, in)
	if err != nil || fresh != target || ctx.Err() != nil {
		return out, changed
	}
	dispatch.DispatchID, err = ident.NewV7()
	if err != nil {
		return out, err
	}
	destination := ""
	record := dispatchReceipt{}
	if client.RemoteDownloadRoot != "" {
		destination = path.Join(client.RemoteDownloadRoot, "cask-collections", dispatch.DispatchID)
		record.ShelfLayout = adapter.ShelfFingerprint(file.ShelfLayout())
	}
	result := s.submitReceipt(dispatch, client, record, func() contract.MovieResult {
		addCtx, end := context.WithTimeout(ctx, sourceTimeout)
		defer end()
		conn := client.driverConnection()
		if s.protectTracker(source.PrivateTrackerOrigin) {
			conn.ProtectSeeding = true
		}
		return downloader.SubmitTorrent(addCtx, conn, file, destination)
	})
	out.Status = result.Status
	return out, nil
}
