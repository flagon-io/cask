package discovery

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/discovery/contract"
)

func blockIndex(list contract.RequestBlocklist, kind string, id int) int {
	return slices.IndexFunc(list.Items, func(b contract.TitleBlock) bool { return b.Media.Kind == kind && b.Media.TMDBID == id })
}
func (st *state) blocks(m contract.Media) bool {
	return blockIndex(st.Blocklist, m.Kind, m.TMDBID) >= 0
}
func validBlocks(list contract.RequestBlocklist) bool {
	if len(list.Items) > 500 || list.Revision < len(list.Items) {
		return false
	}
	for i, b := range list.Items {
		m := b.Media
		if _, err := time.Parse(time.RFC3339Nano, b.CreatedAt); err != nil || !validKind(m.Kind) || m.TMDBID < 1 || m.TMDBID > 2147483647 || m.Title == "" || utf8.RuneCountInString(b.Reason) > 240 || blockIndex(list, m.Kind, m.TMDBID) != i {
			return false
		}
	}
	return true
}

func (s *Service) blocksSnapshot() contract.RequestBlocklist {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.blockSnapshot()
}
func (st *state) blockSnapshot() contract.RequestBlocklist {
	return contract.RequestBlocklist{Revision: st.Blocklist.Revision, Items: append([]contract.TitleBlock{}, st.Blocklist.Items...)}
}

func (s *Service) changeBlock(ctx context.Context, in contract.BlockChange) (contract.RequestBlocklist, error) {
	var empty contract.RequestBlocklist
	if !validKind(in.Kind) || in.TMDBID < 1 || in.TMDBID > 2147483647 || utf8.RuneCountInString(in.Reason) > 240 || in.Action != "block" && in.Action != "unblock" {
		return empty, failure(400, "Invalid title block")
	}
	var entry contract.TitleBlock
	if in.Action == "block" {
		m, err := s.provider.detail(ctx, s.token(), in.Kind, in.TMDBID)
		if err != nil {
			return empty, err
		}
		entry = contract.TitleBlock{Media: contract.Media{Kind: m.Kind, TMDBID: m.TMDBID, Title: m.Title, Year: m.Year, PosterURL: m.PosterURL}, Reason: strings.TrimSpace(in.Reason), CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	}
	// Removing a block never depends on an active metadata connection.
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.state
	list := next.blockSnapshot()
	if list.Revision != in.Revision {
		return empty, failure(409, "Blocklist changed. Refresh before trying again.")
	}
	i := blockIndex(list, in.Kind, in.TMDBID)
	if (i >= 0) == (in.Action == "block") {
		return list, nil
	}
	if i >= 0 {
		list.Items = slices.Delete(list.Items, i, i+1)
	} else {
		if len(list.Items) >= 500 {
			return empty, failure(409, "Remove a block before adding another title")
		}
		list.Items = append([]contract.TitleBlock{entry}, list.Items...)
	}
	list.Revision++
	next.Blocklist = list
	if err := s.commit(next); err != nil {
		return empty, err
	}
	return next.blockSnapshot(), nil
}
