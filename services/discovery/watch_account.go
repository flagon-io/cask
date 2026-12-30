package discovery

import (
	"context"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/flagon-io/cask/pkg/ident"
	"github.com/flagon-io/cask/services/discovery/contract"
)

type watchAccount struct {
	ID        string           `json:"id"`
	Base      string           `json:"base"`
	AccountID string           `json:"account_id"`
	Token     string           `json:"token"`
	Items     []contract.Media `json:"items,omitempty"`
	Checked   time.Time        `json:"checked,omitzero"`
	Next      time.Time        `json:"next"`
	Problem   string           `json:"problem,omitempty"`
}

type watchApproval struct {
	id, challenge string
	expires       time.Time
	busy          bool
}

func (s *Service) validWatchAccounts() bool {
	for owner, c := range s.state.Accounts {
		if owner == "" || len(owner) > 256 || !ident.ValidV7(c.ID) || c.Base == "" || !watchAccountID.MatchString(c.AccountID) || !validToken(c.Token) || c.Token == "" || len(c.Items) > 2*maxAccountListSize || c.Next.IsZero() {
			return false
		}
		for _, m := range c.Items {
			if !validKind(m.Kind) || m.TMDBID < 1 || m.Title == "" {
				return false
			}
		}
	}
	return true
}

func (s *Service) saveAccountLocked(owner string, c watchAccount) error {
	next := s.state
	next.Accounts = maps.Clone(next.Accounts)
	if next.Accounts == nil {
		next.Accounts = map[string]watchAccount{}
	}
	if c.ID == "" {
		delete(next.Accounts, owner)
	} else {
		next.Accounts[owner] = c
		if data, err := json.Marshal(next.Accounts); err != nil || len(data) > 12<<20 {
			return failure(409, "Private watchlist storage is full.")
		}
	}
	return s.commit(next)
}

func (s *Service) accountPage(ctx context.Context, a actor, offset int) (contract.AccountWatchlist, error) {
	var out contract.AccountWatchlist
	s.mu.Lock()
	c := s.state.Accounts[a.subject]
	s.mu.Unlock()
	if offset < 0 || offset > 2*maxAccountListSize {
		return out, failure(400, "Invalid watchlist offset")
	}
	out.LinkID, out.Problem = c.ID, c.Problem
	if !c.Checked.IsZero() {
		out.Checked = c.Checked.UTC().Format(time.RFC3339)
	}
	if !c.Next.IsZero() {
		out.Next = c.Next.UTC().Format(time.RFC3339)
	}
	out.Total, out.Offset = len(c.Items), offset
	out.Items = append([]contract.Media{}, c.Items[min(offset, len(c.Items)):min(offset+40, len(c.Items))]...)
	s.markRequests("all", out.Items)
	if canViewCatalog(ctx) && len(out.Items) > 0 {
		s.enrich(ctx, out.Items)
	}
	return out, nil
}

func (s *Service) beginAccount(ctx context.Context, a actor, now time.Time) (contract.WatchlistApproval, error) {
	var none contract.WatchlistApproval
	s.mu.Lock()
	if s.watchApprovals == nil {
		s.watchApprovals = map[string]*watchApproval{}
	}
	for k, p := range s.watchApprovals {
		if !now.Before(p.expires) {
			delete(s.watchApprovals, k)
		}
	}
	if s.state.Accounts[a.subject].ID != "" || len(s.watchApprovals) >= 256 {
		s.mu.Unlock()
		return none, failure(409, "Already connected or too many pending approvals.")
	}
	p := s.watchApprovals[a.subject]
	if p != nil && p.busy {
		s.mu.Unlock()
		return none, failure(409, "An approval is already in progress.")
	}
	if p == nil {
		id, err := ident.NewV7()
		if err != nil {
			s.mu.Unlock()
			return none, failure(503, "Could not start approval.")
		}
		p = &watchApproval{id: id, expires: now.UTC().Add(15 * time.Minute), busy: true}
		s.watchApprovals[a.subject] = p
		s.mu.Unlock()
		auth, err := s.provider.authorizeAccount(ctx, s.token(), "")
		s.mu.Lock()
		if p != s.watchApprovals[a.subject] {
			s.mu.Unlock()
			return none, failure(409, "Start approval again.")
		}
		if err != nil {
			delete(s.watchApprovals, a.subject)
			s.mu.Unlock()
			return none, err
		}
		p.challenge, p.busy = auth.RequestToken, false
	}
	defer s.mu.Unlock()
	return contract.WatchlistApproval{LinkID: p.id, Expires: p.expires.Format(time.RFC3339), ApprovalURL: "https://www.themoviedb.org/auth/access?request_token=" + url.QueryEscape(p.challenge)}, nil
}

func (s *Service) changeAccount(ctx context.Context, a actor, in contract.AccountWatchlistChange, now time.Time) error {
	if !ident.ValidV7(in.LinkID) || !slices.Contains([]string{"connect", "disconnect", "refresh"}, in.Action) {
		return failure(400, "Invalid account action.")
	}
	owner := a.subject
	stale := failure(409, "This connection changed or expired. Refresh your watchlist.")
	s.mu.Lock()
	c := s.state.Accounts[owner]
	p := s.watchApprovals[owner]
	if in.Action == "disconnect" {
		defer s.mu.Unlock()
		if c.ID == "" {
			if p != nil && p.id == in.LinkID {
				delete(s.watchApprovals, owner)
			}
			return nil
		}
		if c.ID != in.LinkID {
			return stale
		}
		return s.saveAccountLocked(owner, watchAccount{})
	}
	if c.ID != "" {
		s.mu.Unlock()
		if c.ID != in.LinkID {
			return stale
		}
		if in.Action == "connect" {
			return nil
		}
		return s.refreshAccount(ctx, owner, c, now)
	}
	if in.Action != "connect" || p == nil || p.busy || p.id != in.LinkID || !now.Before(p.expires) {
		s.mu.Unlock()
		return stale
	}
	p.busy = true
	s.mu.Unlock()
	auth, err := s.provider.authorizeAccount(ctx, s.token(), p.challenge)
	s.mu.Lock()
	if s.watchApprovals[owner] != p {
		s.mu.Unlock()
		return stale
	}
	if err != nil {
		p.busy = false
		s.mu.Unlock()
		return err
	}
	delete(s.watchApprovals, owner)
	c = watchAccount{ID: p.id, AccountID: auth.AccountID, Token: auth.AccessToken, Base: s.provider.accountBase().String(), Next: now.UTC()}
	err = s.saveAccountLocked(owner, c)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return s.refreshAccount(ctx, owner, c, now)
}

func (s *Service) refreshAccount(ctx context.Context, owner string, c watchAccount, now time.Time) error {
	fetch, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	items, readErr := s.provider.accountTitles(fetch, c)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// An unlink or a newer sync wins, even during a multi-page read.
	current := s.state.Accounts[owner]
	if current.ID != c.ID || current.Next != c.Next {
		return nil
	}
	if readErr == nil {
		c.Items, c.Checked, c.Next, c.Problem = items, now.UTC(), now.UTC().Add(24*time.Hour), ""
		if err := s.saveAccountLocked(owner, c); err == nil {
			return nil
		}
		current.Problem = "Could not store the watchlist. Check available space."
	} else {
		current.Problem = "Could not sync both watchlists. Check TMDB access and the 1,000-title limit per type."
	}
	current.Next = now.UTC().Add(time.Hour + time.Duration(rand.IntN(600))*time.Second)
	return s.saveAccountLocked(owner, current)
}

func (s *Service) syncAccountWatchlist(ctx context.Context, now time.Time) error {
	s.mu.Lock()
	var owner string
	var oldest watchAccount
	for id, c := range s.state.Accounts {
		if !c.Next.After(now) && (owner == "" || c.Next.Before(oldest.Next)) {
			owner, oldest = id, c
		}
	}
	s.mu.Unlock()
	if owner == "" {
		return nil
	}
	return s.refreshAccount(ctx, owner, oldest, now)
}

func (s *Service) registerWatchAccounts(register func(string, bool, func(http.ResponseWriter, *http.Request, actor))) {
	register("POST /v1/watchlist/account/approval", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		w.Header().Set("Cache-Control", "no-store")
		out, err := s.beginAccount(r.Context(), a, time.Now().UTC())
		response(w, out, err)
	})
	register("GET /v1/watchlist/account", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			var err error
			offset, err = strconv.Atoi(raw)
			if err != nil {
				response(w, nil, failure(400, "Invalid offset."))
				return
			}
		}
		out, err := s.accountPage(r.Context(), a, offset)
		response(w, out, err)
	})
	register("PUT /v1/watchlist/account", false, func(w http.ResponseWriter, r *http.Request, a actor) {
		var in contract.AccountWatchlistChange
		if err := decode(w, r, &in); err != nil {
			response(w, nil, err)
			return
		}
		if err := s.changeAccount(r.Context(), a, in, time.Now().UTC()); err != nil {
			response(w, nil, err)
			return
		}
		out, err := s.accountPage(r.Context(), a, 0)
		response(w, out, err)
	})
}
