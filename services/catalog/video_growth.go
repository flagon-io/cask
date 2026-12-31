package catalog

import (
	"context"
	"database/sql"
	"errors"
	"github.com/flagon-io/cask/services/catalog/contract"
	"math"
	"time"
)

// A partial scan must never contribute to the trend. Keep the last complete
// sample per UTC day in the same transaction as the observed files.
func recordVideoTotal(ctx context.Context, tx *sql.Tx, now time.Time) error {
	now = now.UTC()
	if _, err := tx.ExecContext(ctx, "DELETE FROM video_totals WHERE day<? OR day>?", now.AddDate(0, 0, -30).Format(time.DateOnly), now.Format(time.DateOnly)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO video_totals(day,scanned,bytes)
 SELECT ?,?,coalesce(sum(bytes),0) FROM files WHERE change<>'missing'`, now.Format(time.DateOnly), now.Format(time.RFC3339Nano))
	return err
}

func videoGrowth(ctx context.Context, db *sql.DB, lastScan string) (*contract.VideoGrowth, error) {
	var g contract.VideoGrowth
	var baseline int64
	err := db.QueryRowContext(ctx, `SELECT first.scanned,first.bytes,last.bytes
 FROM video_totals first JOIN video_totals last ON last.scanned=?
 ORDER BY first.day LIMIT 1`, lastScan).Scan(&g.Since, &baseline, &g.Bytes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	first, err := time.Parse(time.RFC3339Nano, g.Since)
	if err != nil {
		return nil, err
	}
	last, err := time.Parse(time.RFC3339Nano, lastScan)
	if err != nil {
		return nil, err
	}
	g.ChangeBytes = g.Bytes - baseline
	if span := last.Sub(first); span >= 7*24*time.Hour {
		forecast := float64(g.Bytes) + float64(g.ChangeBytes)*(30*24/span.Hours())
		if forecast < math.MaxInt64 {
			n := max(int64(0), int64(math.Round(forecast)))
			g.ProjectedBytes = &n
		}
	}
	return &g, nil
}
