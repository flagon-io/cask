package catalog

import (
	"context"
	"database/sql"

	"github.com/flagon-io/cask/services/catalog/contract"
)

type subtitleUpdate struct {
	track, variant string
	file           int
	sync           bool
}

// Only provider downloads with a recorded non-exact score qualify. Unknown
// provenance, manual uploads and renamed copies without a unique match stay put.
func (s *Service) findSubtitleUpgrade(ctx context.Context, db *sql.DB, v *localVideo, p contract.SubtitlePlan, u *subtitleUpdate) error {
	rows, err := db.QueryContext(ctx, `SELECT i.id,i.variant,o.provider_file,a.sample FROM imported_subtitles i
 JOIN subtitle_origin o ON i.video=o.video AND i.id=o.track
 JOIN subtitle_identity a ON a.video=i.video
 WHERE i.video=? AND i.language=? AND o.score<100 AND a.anchor=?`, p.Video, p.Language, subtitleAnchor(v))
	if err != nil {
		return err
	}
	defer rows.Close()
	var proposed subtitleUpdate
	var sample string
	for rows.Next() {
		var c subtitleUpdate
		if err := rows.Scan(&c.track, &c.variant, &c.file, &sample); err != nil {
			return err
		}
		if !coversSubtitle(contract.PlaybackSubtitle{Language: p.Language, Variant: c.variant}, p) {
			continue
		}
		if proposed.track != "" {
			return nil
		}
		proposed = c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if proposed.track != "" && sample != "" && sample == s.subtitleSample(v) {
		proposed.sync = u.sync
		*u = proposed
	}
	return nil
}
