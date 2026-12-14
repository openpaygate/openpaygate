package sqlite

import (
	"context"
	"database/sql"
	"time"
)

func (q *repo) GetSystemSettings(ctx context.Context) (map[string]string, error) {
	rows, err := q.r.QueryContext(ctx, `SELECT key, value FROM system_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

func (q *repo) SetSystemSettings(ctx context.Context, kv map[string]string) error {
	if len(kv) == 0 {
		return nil
	}
	upsert := func(w dbtx) error {
		now := time.Now().UTC()
		for k, v := range kv {
			if _, err := w.ExecContext(ctx, `
				INSERT INTO system_settings (key, value, updated_at)
				VALUES (?, ?, ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
				k, v, now,
			); err != nil {
				return err
			}
		}
		return nil
	}
	if db, ok := q.w.(*sql.DB); ok {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if err := upsert(tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	return upsert(q.w)
}
