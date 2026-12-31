package acquisition

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"time"

	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
	catalog "github.com/flagon-io/cask/services/catalog/contract"
)

func (s *Service) reviewCompleted(ctx context.Context, token string, in contract.ShelfSearch, target catalog.ShelfTarget, c savedConnection) (contract.ShelfSearchResult, error) {
	out := contract.ShelfSearchResult{Items: []contract.ShelfCandidate{}}
	unavailable := fail(409, "Check the completed transfer, client mapping and watched release identity.")
	if c.RemoteDownloadRoot == "" {
		return out, unavailable
	}
	driver, _, _ := s.registry.Get(c.Kind)
	reader, ok := driver.(adapter.ShelfReader)
	if !ok {
		return out, unavailable
	}
	s.writeMu.Lock()
	var found dispatchReceipt
	for _, r := range s.receipts {
		if r.ShelfLayout == "" || r.Binding != c.binding() || r.Hash == "" {
			continue
		}
		dispatch := contract.MovieDispatch{Search: contract.MovieSearch{RequestID: "shelf/" + in.Kind + "/" + target.ProviderID}, Selection: contract.MovieSelection{ClientID: c.ID, ClientRevision: c.Revision, ReleaseID: r.Hash}}
		if receiptIdentity(dispatch) == r.Identity {
			found = r
			break
		}
	}
	s.writeMu.Unlock()
	if found.ID == "" {
		return out, unavailable
	}
	checkCtx, stop := context.WithTimeout(ctx, sourceTimeout)
	files, err := reader.CompletedShelf(checkCtx, c.driverConnection(), found.Hash, path.Join(c.RemoteDownloadRoot, "cask-collections", found.ID))
	stop()
	if err != nil || adapter.ShelfFingerprint(files) != found.ShelfLayout {
		return out, unavailable
	}
	current, ok := s.connection(c.ID)
	if !ok || current.binding() != c.binding() || !s.canSubmit(current) {
		return out, unavailable
	}
	body, _ := json.Marshal(catalog.ShelfDelivery{Kind: in.Kind, DispatchID: found.ID, Subfolder: c.DownloadSubfolder, Watch: in.Watch, Revision: in.Revision, ProviderID: target.ProviderID, Selection: in.Selection, Files: files})
	req, err := http.NewRequestWithContext(ctx, "POST", s.catalogTarget.JoinPath("..", "completed").String(), bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Cask-Admin", "true")
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 37 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return out, unavailable
	}
	defer res.Body.Close()
	var inbox catalog.CollectionInbox
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&inbox) != nil {
		return out, unavailable
	}
	if inbox.Imported {
		out.Status = "imported"
		return out, nil
	}
	if len(inbox.Offers) != 1 {
		return out, unavailable
	}
	item := inbox.Offers[0]
	out.Status = "ready"
	out.Items = append(out.Items, contract.ShelfCandidate{Title: item.Folder, Bytes: item.Bytes, Selection: item.Selection})
	return out, nil
}
