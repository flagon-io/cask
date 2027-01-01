package acquisition

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"slices"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/acquisition/adapter"
	"github.com/flagon-io/cask/services/acquisition/contract"
)

// Keep the last submissions independently of user configuration. A missing,
// evicted or incomplete receipt is never proof that another add is safe.
const receiptLimit = 512
const receiptBytes = 512 << 10
const maxNZBAliases = 4

var receiptKey = regexp.MustCompile(`^[a-f0-9]{64}$`)

type dispatchReceipt struct {
	ShelfLayout string   `json:"shelf_layout,omitempty"`
	ReleaseKey  string   `json:"release_key,omitempty"`
	Articles    string   `json:"articles,omitempty"`
	Aliases     []string `json:"aliases,omitempty"`
	ReviewHash  string   `json:"review_hash,omitempty"`
	ID          string   `json:"id"`
	Identity    string   `json:"identity"`
	Binding     string   `json:"binding"`
	Hash        string   `json:"hash,omitempty"`
}

func receiptIdentity(in contract.MovieDispatch) string {
	// Runtime and policy may be refreshed between dispatch and recovery. Pin
	// the operation to the request, exact release and versioned client.
	selection, _ := json.Marshal(in.Selection)
	return adapter.OpaqueID(in.Search.RequestID, string(selection))
}

func (s *Service) loadReceipts() error {
	f, err := os.Open(s.path + ".receipts")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	invalid := errors.New("invalid acquisition submission receipts")
	if err != nil {
		return invalid
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, receiptBytes+1))
	if err != nil || len(b) > receiptBytes || json.Unmarshal(b, &s.receipts) != nil || s.receipts == nil || len(s.receipts) > receiptLimit {
		return invalid
	}
	seen := map[string]bool{}
	for _, r := range s.receipts {
		if r.ShelfLayout != "" && !receiptKey.MatchString(r.ShelfLayout) || !ident.ValidV7(r.ID) || seen[r.ID] || !receiptKey.MatchString(r.Identity) || !receiptKey.MatchString(r.Binding) || len(r.Hash) > 256 {
			return invalid
		}
		if r.ReleaseKey != "" || r.Articles != "" || len(r.Aliases) != 0 {
			if r.ReviewHash != "" || !receiptKey.MatchString(r.ReleaseKey) || !receiptKey.MatchString(r.Articles) || len(r.Aliases) > maxNZBAliases || slices.ContainsFunc(r.Aliases, func(v string) bool { return !receiptKey.MatchString(v) }) {
				return invalid
			}
		}
		seen[r.ID] = true
		if r.ReviewHash != "" && (r.Hash != "" || adapter.MagnetHash("magnet:?xt=urn:btih:"+r.ReviewHash) != r.ReviewHash) {
			return invalid
		}
	}
	return nil
}

func (s *Service) saveReceipts(next []dispatchReceipt) error {
	if s.path != "" {
		b, err := json.Marshal(next)
		if err != nil || len(b) > receiptBytes || writeSnapshot(s.path+".receipts", b) != nil {
			return errors.New("could not persist submission receipt")
		}
	}
	s.receipts = next
	return nil
}

func (s *Service) receiptLocked(in contract.MovieDispatch) (contract.MovieResult, bool) {
	review := contract.MovieResult{Status: "needs_review", Message: "Could not verify a matching submission. Check the download client."}
	for _, r := range s.receipts {
		if r.ID != in.DispatchID {
			continue
		}
		c, ok := s.connection(in.Selection.ClientID)
		if r.Identity != receiptIdentity(in) || !ok || !s.canSubmit(c) || c.binding() != r.Binding || c.Revision != in.Selection.ClientRevision {
			return review, true
		}
		if r.Hash == "" {
			if r.ReviewHash != "" {
				review.ReviewHash, review.DispatchID, review.ClientBinding = r.ReviewHash, r.ID, r.Binding
			}
			return review, true
		}
		preview := ""
		if c.Kind == adapter.Engine {
			preview = adapter.OpaqueID(c.ID, r.Hash)
		}
		return contract.MovieResult{PreviewID: preview, Status: "submitted", Message: "Recovered the original submission. Follow progress in Activity.", DispatchID: r.ID, Hash: r.Hash, ClientBinding: r.Binding}, true
	}
	return review, false
}

// Called under writeMu after duplicate receipt and connection checks. Reserve
// the ID before the external side effect. Only a confirmed response fills it.
func (s *Service) submitTorrentOnce(in contract.MovieDispatch, c savedConnection, hash string, add func() contract.MovieResult) contract.MovieResult {
	result := s.submitOnce(in, c, add)
	// Only an ambiguous result after the adapter's duplicate preflight
	// permits review. An empty reservation or a blocked add never does.
	if result.Status == "needs_review" && in.DispatchID != "" && hash != "" && adapter.MagnetHash("magnet:?xt=urn:btih:"+hash) == hash {
		next := slices.Clone(s.receipts)
		next[0].ReviewHash = hash
		if s.saveReceipts(next) == nil {
			result.ReviewHash, result.DispatchID, result.ClientBinding = hash, in.DispatchID, c.binding()
		}
	}
	return result
}

func (s *Service) submitOnce(in contract.MovieDispatch, c savedConnection, add func() contract.MovieResult) contract.MovieResult {
	return s.submitReceipt(in, c, dispatchReceipt{}, add)
}

func (s *Service) submitReceipt(in contract.MovieDispatch, c savedConnection, record dispatchReceipt, add func() contract.MovieResult) contract.MovieResult {
	if s.clientsReadOnly {
		return contract.MovieResult{Status: "blocked", Message: "Download client submissions are disabled."}
	}
	if in.DispatchID != "" {
		record.ID, record.Identity, record.Binding = in.DispatchID, receiptIdentity(in), c.binding()
		next := append([]dispatchReceipt{record}, s.receipts...)
		if err := s.saveReceipts(next[:min(len(next), receiptLimit)]); err != nil {
			return contract.MovieResult{Status: "blocked", Message: "Cannot save submission state. Check storage before retrying."}
		}
	}
	result := add()
	if result.Status == "submitted" {
		result.ClientBinding = c.binding()
		if in.DispatchID != "" && result.Hash != "" && len(result.Hash) <= 256 {
			next := append([]dispatchReceipt(nil), s.receipts...)
			next[0].Hash = result.Hash
			// A failed second write leaves the reservation in place. Still return
			// the client's confirmation to a caller that can persist it directly.
			if s.saveReceipts(next) == nil {
				result.DispatchID = in.DispatchID
				if c.Kind == adapter.Engine {
					result.PreviewID = adapter.OpaqueID(c.ID, result.Hash)
				}
			}
		}
	}
	return result
}

// Only a confirmed submission explicitly excluded by Discovery can supply
// aliases. Removing the exclusion immediately restores the whole group.
func (r dispatchReceipt) excludedBy(q contract.MovieSearch) bool {
	if r.Hash == "" || r.Articles == "" {
		return false
	}
	if q.SeasonPack {
		return slices.ContainsFunc(q.SkippedPacks, func(p contract.PackExclusion) bool { return p.Key == r.ReleaseKey })
	}
	return slices.Contains(q.SkipKeys, r.ReleaseKey)
}

func (s *Service) skippedNZBNames(q contract.MovieSearch) map[string]bool {
	if len(q.SkipKeys)+len(q.SkippedPacks) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	names := map[string]bool{}
	for _, r := range s.receipts {
		if r.excludedBy(q) {
			for _, alias := range r.Aliases {
				names[alias] = true
			}
		}
	}
	return names
}

// Called under writeMu. A new name is eligible for automatic reselection
// only after its exclusion is durable. Never submit a known duplicate.
func (s *Service) submitNZBOnce(in contract.MovieDispatch, c savedConnection, key, name, articles string, add func() contract.MovieResult) contract.MovieResult {
	if articles == "" {
		return contract.MovieResult{Status: "blocked", Message: "Could not verify the selected NZB."}
	}
	for i, r := range s.receipts {
		if r.Articles != articles || !r.excludedBy(in.Search) {
			continue
		}
		blocked := contract.MovieResult{Status: "blocked", Message: "This NZB contains the same articles as a skipped release. Choose another release."}
		alias := adapter.OpaqueID("nzb-alias", words(name))
		if len(r.Aliases) >= maxNZBAliases || slices.Contains(r.Aliases, alias) {
			return blocked
		}
		next := slices.Clone(s.receipts)
		next[i].Aliases = append(slices.Clone(r.Aliases), alias)
		if s.saveReceipts(next) != nil || in.Search.Rule == nil || in.DispatchID == "" {
			return blocked
		}
		return contract.MovieResult{Status: "skipped_mirror"}
	}
	var record dispatchReceipt
	if key != "" {
		record.ReleaseKey, record.Articles = key, articles
	}
	return s.submitReceipt(in, c, record, add)
}
