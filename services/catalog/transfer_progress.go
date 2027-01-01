package catalog

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/flagon-io/cask/pkg/auth"
	"github.com/flagon-io/cask/services/catalog/contract"
)

var playbackKey = regexp.MustCompile("^[0-9a-f]{64}$")

const transferSchema = `
 CREATE TABLE IF NOT EXISTS playback_links(
 transfer TEXT PRIMARY KEY, video TEXT NOT NULL
 ) WITHOUT ROWID;
`

// The mapping and migration commit together. Never attach a transfer to a
// different edition on retry, or replace a position saved by a library player.
func (s *Service) linkTransfer(ctx context.Context, link contract.PlaybackLink) error {
	if !playbackKey.MatchString(link.Transfer) || !playbackKey.MatchString(link.Video) {
		return errNotFound
	}
	db, err := s.progressStore()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return errPersistence
	}
	defer tx.Rollback()
	result, err := tx.Exec("INSERT OR IGNORE INTO playback_links(transfer,video) VALUES(?,?)", link.Transfer, link.Video)
	if err != nil {
		return errPersistence
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return errPersistence
	}
	if inserted == 0 {
		var existing string
		if tx.QueryRow("SELECT video FROM playback_links WHERE transfer=?", link.Transfer).Scan(&existing) != nil {
			return errPersistence
		}
		if existing != link.Video {
			return staleProgress
		}
		return nil
	}
	if _, err = tx.Exec("UPDATE OR IGNORE playback_progress SET video=? WHERE video=?", link.Video, "transfer:"+link.Transfer); err != nil || tx.Commit() != nil {
		return errPersistence
	}
	return nil
}

func progressKey(tx *sql.Tx, id string, viewer []byte) (string, error) {
	var video string
	err := tx.QueryRow("SELECT video FROM playback_links WHERE transfer=?", id).Scan(&video)
	if errors.Is(err, sql.ErrNoRows) {
		return "transfer:" + id, nil
	}
	if err != nil {
		return "", errPersistence
	}
	// A remaining row means the library already had progress for this
	// viewer. Block stale transfer writes even if both revisions happen to match.
	var conflict bool
	if tx.QueryRow("SELECT EXISTS(SELECT 1 FROM playback_progress WHERE viewer=? AND video=?)", viewer, "transfer:"+id).Scan(&conflict) != nil {
		return "", errPersistence
	}
	if conflict {
		return "", staleProgress
	}
	return video, nil
}

func (s *Service) transferPosition(ctx context.Context, subject, id string) (contract.TransferPosition, error) {
	var out contract.TransferPosition
	db, err := s.progressStore()
	if err != nil {
		return out, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, errPersistence
	}
	defer tx.Rollback()
	viewer := sha256.Sum256([]byte(subject))
	key, err := progressKey(tx, id, viewer[:])
	if err != nil {
		return out, err
	}
	if key != "transfer:"+id {
		out.Video = key
	}
	var p contract.PlaybackProgress
	err = tx.QueryRow("SELECT seconds,duration,completed,revision,updated_at FROM playback_progress WHERE viewer=? AND video=?", viewer[:], key).Scan(&p.Seconds, &p.Duration, &p.Completed, &p.Revision, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, errPersistence
	}
	out.Progress = &p
	return out, nil
}

func (s *Service) registerTransferProgress(mux *http.ServeMux, token string) {
	mux.Handle("POST /v1/availability/link-transfer", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var link contract.PlaybackLink
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&link) != nil || dec.Decode(new(any)) != io.EOF {
			w.WriteHeader(400)
			return
		}
		err := s.linkTransfer(r.Context(), link)
		if errors.Is(err, staleProgress) {
			w.WriteHeader(409)
			return
		}
		connectionResponse(w, link, err)
	})))
	for _, method := range []string{"GET", "PUT"} {
		mux.Handle(method+" /v1/playback/transfers/{id}/progress", auth.RequireService(token, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			subject, id := r.Header.Get("X-Cask-Subject"), r.PathValue("id")
			if subject == "" || len(subject) > 256 || !playbackKey.MatchString(id) || r.Header.Get("X-Cask-Verified-Transfer") != id {
				w.WriteHeader(403)
				return
			}
			if method == "GET" {
				out, err := s.transferPosition(r.Context(), subject, id)
				if errors.Is(err, staleProgress) {
					w.WriteHeader(409)
					return
				}
				connectionResponse(w, out, err)
				return
			}
			var in contract.PlaybackWrite
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				w.WriteHeader(400)
				return
			}
			out, err := s.writePosition(subject, id, in, true)
			if errors.Is(err, staleProgress) {
				w.WriteHeader(409)
				return
			}
			connectionResponse(w, out, err)
		})))
	}
}
