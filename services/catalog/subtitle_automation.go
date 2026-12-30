package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/flagon-io/cask/services/catalog/contract"
)

// Additive to playback schema v1. The singleton owns the scan position and
// the daily allowance. Editing a rule cannot reset today's usage.
const subtitleAutomationSchema = `
CREATE TABLE IF NOT EXISTS subtitle_automation(
 singleton INTEGER PRIMARY KEY CHECK(singleton=1),revision INTEGER NOT NULL,
 settings TEXT NOT NULL,day TEXT NOT NULL DEFAULT '',used INTEGER NOT NULL DEFAULT 0,
 cursor INTEGER NOT NULL DEFAULT 0,library_count INTEGER NOT NULL DEFAULT 0,due INTEGER NOT NULL DEFAULT 0,message TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS subtitle_auto_checks(
 scope TEXT PRIMARY KEY, video TEXT NOT NULL, title TEXT NOT NULL,
 language TEXT NOT NULL,kind TEXT NOT NULL,checked INTEGER NOT NULL,due INTEGER NOT NULL,
 status TEXT NOT NULL,message TEXT NOT NULL,selection TEXT NOT NULL DEFAULT '',provider_file INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS subtitle_auto_recent ON subtitle_auto_checks(checked DESC);
CREATE UNIQUE INDEX IF NOT EXISTS subtitle_auto_reservation ON subtitle_auto_checks(video,provider_file) WHERE provider_file>0;
`

type subtitleSettings struct {
	contract.SubtitleAutomationConfig
	cursor, used, count int
	due                 int64
	message             string
}

func validSubtitleConfig(c contract.SubtitleAutomationConfig) bool {
	if c.Revision < 0 || !slices.Contains([]string{"movies", "series", "both"}, c.Scope) || c.DailyLimit < 1 || c.DailyLimit > 100 || len(c.Rules) < 1 || len(c.Rules) > 5 {
		return false
	}
	for i, r := range c.Rules {
		if !validSubtitleRule(r.Language, r.Kind) || slices.Contains(c.Rules[:i], r) {
			return false
		}
	}
	return true
}

func readSubtitleSettings(ctx context.Context, db *sql.DB, now time.Time) (subtitleSettings, error) {
	var a subtitleSettings
	var raw, day string
	var rev int
	err := db.QueryRowContext(ctx, "SELECT revision,settings,day,used,cursor,library_count,due,message FROM subtitle_automation WHERE singleton=1").Scan(&rev, &raw, &day, &a.used, &a.cursor, &a.count, &a.due, &a.message)
	if errors.Is(err, sql.ErrNoRows) {
		a.Scope = "both"
		a.DailyLimit = 5
		a.Rules = []contract.LibrarySubtitleRule{{Language: "en", Kind: "full"}}
		return a, nil
	}
	if err != nil || json.Unmarshal([]byte(raw), &a.SubtitleAutomationConfig) != nil || a.Revision != rev || !validSubtitleConfig(a.SubtitleAutomationConfig) || a.cursor < 0 || a.used < 0 {
		return a, errPersistence
	}
	if day < now.UTC().Format(time.DateOnly) {
		a.used = 0
	}
	return a, nil
}

var errSubtitleRevision = errors.New("Subtitle automation changed. Refresh the settings before saving.")
var errSubtitleSettings = errors.New("Check the scope, unique language requirements, daily limit and server download settings.")

func setSubtitleSettings(ctx context.Context, db *sql.DB, in contract.SubtitleAutomationConfig, now time.Time) error {
	if !validSubtitleConfig(in) || in.Enabled && !downloadsEnabled() {
		return errSubtitleSettings
	}
	current, err := readSubtitleSettings(ctx, db, now)
	if err != nil {
		return err
	}
	if current.Upgrade == in.Upgrade && current.AutoSync == in.AutoSync && current.Scope == in.Scope && current.Enabled == in.Enabled && current.DailyLimit == in.DailyLimit && slices.Equal(current.Rules, in.Rules) && (current.Revision == in.Revision || current.Revision == in.Revision+1) {
		return nil
	}
	if current.Revision != in.Revision {
		return errSubtitleRevision
	}
	in.Revision++
	raw, err := json.Marshal(in)
	if err != nil {
		return errPersistence
	}
	result, err := db.ExecContext(ctx, `INSERT INTO subtitle_automation(singleton,revision,settings) VALUES(1,?,?)
 ON CONFLICT(singleton) DO UPDATE SET revision=excluded.revision,settings=excluded.settings,cursor=0,due=0,message=''
 WHERE subtitle_automation.revision=excluded.revision-1`, in.Revision, string(raw))
	if err != nil {
		return errPersistence
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errSubtitleRevision
	}
	return nil
}

func subtitleAutomation(ctx context.Context, db *sql.DB, now time.Time) (contract.SubtitleAutomation, error) {
	out := contract.SubtitleAutomation{Available: downloadsEnabled(), Recent: []contract.SubtitleAutomationResult{}}
	a, err := readSubtitleSettings(ctx, db, now)
	if err != nil {
		return out, err
	}
	out.SubtitleAutomationConfig = a.SubtitleAutomationConfig
	out.Used = a.used
	out.Message = a.message
	if a.Enabled && out.Available {
		switch {
		case a.used >= a.DailyLimit:
			out.Next = now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour).Format(time.RFC3339)
			out.Message = "Daily search limit reached."
		case a.due > now.Unix():
			out.Next = time.Unix(a.due, 0).UTC().Format(time.RFC3339)
		case a.message == "":
			out.Message = "Waiting for the next library check."
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT title,language,kind,checked,status,message FROM subtitle_auto_checks ORDER BY checked DESC,rowid DESC LIMIT 30")
	if err != nil {
		return out, errPersistence
	}
	defer rows.Close()
	for rows.Next() {
		var r contract.SubtitleAutomationResult
		var checked int64
		if rows.Scan(&r.Title, &r.Language, &r.Kind, &checked, &r.Status, &r.Message) != nil {
			return out, errPersistence
		}
		if r.Status == "searching" && now.Unix()-checked > 90 {
			r.Status = "unavailable"
			r.Message = "Search interrupted. A later pass can check again after 24 hours."
		}
		r.Checked = time.Unix(checked, 0).UTC().Format(time.RFC3339)
		out.Recent = append(out.Recent, r)
	}
	if rows.Err() != nil {
		return out, errPersistence
	}
	return out, nil
}

func (s *Service) registerSubtitleAutomation(register func(string, func(http.ResponseWriter, *http.Request, snapshot, string))) {
	handle := func(w http.ResponseWriter, r *http.Request, _ snapshot, _ string) {
		if r.Header.Get("X-Cask-Admin") != "true" {
			http.Error(w, "Forbidden", 403)
			return
		}
		db, err := s.progressStore()
		if err != nil {
			connectionResponse(w, nil, errPersistence)
			return
		}
		ctx, now := r.Context(), time.Now().UTC()
		if r.Method == "PUT" {
			var in contract.SubtitleAutomationConfig
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				connectionResponse(w, nil, errSubtitleSettings)
				return
			}
			if err := setSubtitleSettings(ctx, db, in, now); err != nil {
				if err == errSubtitleRevision {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(409)
					_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
				} else {
					connectionResponse(w, nil, err)
				}
				return
			}
		}
		out, err := subtitleAutomation(ctx, db, now)
		connectionResponse(w, out, err)
	}
	register("GET /v1/playback/subtitle-automation", handle)
	register("PUT /v1/playback/subtitle-automation", handle)
}
