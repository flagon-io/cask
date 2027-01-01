package catalog

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flagon-io/cask/services/catalog/contract"
)

const libraryRulesSchema = `CREATE TABLE IF NOT EXISTS library_rules (
 viewer BLOB PRIMARY KEY, revision INTEGER NOT NULL, rules BLOB NOT NULL
) WITHOUT ROWID`

var rulePlayer = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")

func validLibraryRules(in contract.LibraryRules) bool {
	if in.Revision < 0 || in.Rules == nil || len(in.Rules) > 24 {
		return false
	}
	seen := map[string]bool{}
	for _, r := range in.Rules {
		key := strings.ToLower(strings.TrimSpace(r.Name))
		if key == "" || seen[key] || r.Name != strings.TrimSpace(r.Name) || utf8.RuneCountInString(r.Name) > 60 ||
			utf8.RuneCountInString(r.Genre) > 100 || utf8.RuneCountInString(r.Query) > 200 ||
			strings.IndexFunc(r.Name+r.Genre+r.Query, unicode.IsControl) >= 0 ||
			!slices.Contains([]string{"", "movie", "series"}, r.Kind) ||
			!slices.Contains([]string{"", "title_desc", "year_desc", "year_asc", "recent", "added"}, r.Sort) ||
			r.Player != "" && !rulePlayer.MatchString(r.Player) {
			return false
		}
		seen[key] = true
	}
	return true
}

func (s *Service) serveLibraryRules(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	subject := r.Header.Get("X-Cask-Viewer")
	if subject == "" {
		w.WriteHeader(403)
		return
	}
	digest := sha256.Sum256([]byte(subject))
	viewer := digest[:]
	if r.URL.Path == "/v1/household-rules" {
		if r.Method == "PUT" && r.Header.Get("X-Cask-Admin") != "true" {
			w.WriteHeader(403)
			return
		}
		// A distinct length from every private SHA-256 viewer key.
		viewer = []byte("household")
	}
	ctx := r.Context()
	db, err := s.progressStore()
	if err != nil {
		w.WriteHeader(503)
		return
	}
	out := contract.LibraryRules{Rules: []contract.LibraryRule{}}
	if r.Method == "PUT" {
		out.Rules = nil
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96<<10))
		d.DisallowUnknownFields()
		if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || !validLibraryRules(out) {
			w.WriteHeader(422)
			return
		}
		b, _ := json.Marshal(out.Rules)
		// One compare-and-swap also handles the initial write, without
		// allowing a stale tab to replace a newer set of rules.
		err = db.QueryRowContext(ctx, `INSERT INTO library_rules(viewer,revision,rules)
 SELECT ?,1,? WHERE ?=0 OR EXISTS(SELECT 1 FROM library_rules WHERE viewer=?)
 ON CONFLICT(viewer) DO UPDATE SET revision=revision+1,rules=excluded.rules
 WHERE revision=? RETURNING revision`, viewer, b, out.Revision, viewer, out.Revision).Scan(&out.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(412)
			return
		}
	} else {
		var b []byte
		err = db.QueryRowContext(ctx, "SELECT revision,rules FROM library_rules WHERE viewer=?", viewer).Scan(&out.Revision, &b)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		} else if err == nil {
			err = json.Unmarshal(b, &out.Rules)
		}
	}
	if err != nil {
		w.WriteHeader(503)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}
