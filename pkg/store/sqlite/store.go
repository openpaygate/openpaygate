package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/shopspring/decimal"
	_ "modernc.org/sqlite"

	"github.com/openpaygate/openpaygate/pkg/chain"
	"github.com/openpaygate/openpaygate/pkg/domain"
	"github.com/openpaygate/openpaygate/pkg/store/migrations"
)

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type rowScanner interface {
	Scan(dest ...any) error
}

// Store implements domain.Store using pure-Go modernc.org/sqlite with separate read/write pools.
type Store struct {
	writeDB *sql.DB
	readDB  *sql.DB
	repo
}

// RawTxProvider is implemented by transactional TxStore instances backed by a *sql.Tx,
// allowing embedders to share the same atomic SQL transaction without leaking *sql.Tx into pkg/domain.
type RawTxProvider interface {
	SQLTx() *sql.Tx
}

type repo struct {
	w     dbtx
	r     dbtx
	sqlTx *sql.Tx
}

func (q *repo) SQLTx() *sql.Tx { return q.sqlTx }

func buildSQLiteDSN(dsn string, readOnly bool) string {
	if dsn == ":memory:" {
		return dsn
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	params := []string{
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=busy_timeout(5000)",
		"_pragma=foreign_keys(ON)",
		"_pragma=temp_store(MEMORY)",
		"_pragma=cache_size(-32000)",
		"_pragma=mmap_size(268435456)",
	}
	if readOnly {
		params = append(params, "_pragma=query_only(ON)")
	} else {
		params = append(params, "_txlock=immediate")
	}
	return dsn + sep + strings.Join(params, "&")
}

// Open initializes SQLite in WAL mode with DSN-level PRAGMAs applied to every pool connection.
func Open(ctx context.Context, dsn string) (*Store, error) {
	if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
		if dir := filepath.Dir(dsn); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create sqlite data dir: %w", err)
			}
		}
	}

	writeDB, err := sql.Open("sqlite", buildSQLiteDSN(dsn, false))
	if err != nil {
		return nil, fmt.Errorf("open sqlite write pool: %w", err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)
	if dsn == ":memory:" {
		for _, p := range []string{"PRAGMA foreign_keys=ON;", "PRAGMA busy_timeout=5000;"} {
			if _, err := writeDB.ExecContext(ctx, p); err != nil {
				_ = writeDB.Close()
				return nil, err
			}
		}
	} else if err := writeDB.PingContext(ctx); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	readDB := writeDB
	if dsn != ":memory:" {
		readDB, err = sql.Open("sqlite", buildSQLiteDSN(dsn, true))
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite read pool: %w", err)
		}
		readDB.SetMaxOpenConns(4)
		readDB.SetMaxIdleConns(4)
		if err := readDB.PingContext(ctx); err != nil {
			_ = readDB.Close()
			_ = writeDB.Close()
			return nil, err
		}
	}

	return &Store{writeDB: writeDB, readDB: readDB, repo: repo{w: writeDB, r: readDB}}, nil
}

func (s *Store) WriteDB() *sql.DB { return s.writeDB }

func (s *Store) ReadDB() *sql.DB { return s.readDB }

func (s *Store) Migrate(ctx context.Context) error {
	subFS, err := fs.Sub(migrations.SQLiteFS, "sqlite")
	if err != nil {
		return fmt.Errorf("load sqlite migrations fs: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, s.writeDB, subFS)
	if err != nil {
		return fmt.Errorf("init goose provider: %w", err)
	}
	_, err = provider.Up(ctx)
	return err
}

func (s *Store) Ping(ctx context.Context) error { return s.readDB.PingContext(ctx) }

func (s *Store) Close() error {
	var err1, err2 error
	if s.readDB != nil && s.readDB != s.writeDB {
		err1 = s.readDB.Close()
	}
	if s.writeDB != nil {
		err2 = s.writeDB.Close()
	}
	return errors.Join(err1, err2)
}

func (s *Store) RunInRawTx(ctx context.Context, fn func(ctx context.Context, tx domain.TxStore, sqlTx *sql.Tx) error) error {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(ctx, &repo{w: tx, r: tx, sqlTx: tx}, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RunInTx(ctx context.Context, fn func(ctx context.Context, tx domain.TxStore) error) error {
	return s.RunInRawTx(ctx, func(ctx context.Context, tx domain.TxStore, _ *sql.Tx) error {
		return fn(ctx, tx)
	})
}

func collectRows[T any](rows *sql.Rows, scan func(rowScanner) (T, error)) ([]T, error) {
	defer rows.Close()
	var out []T
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func canonicalAddr(addr string) string {
	trimmed := strings.TrimSpace(addr)
	if chain.IsHexAddress(trimmed) {
		if norm, err := chain.ChecksumEVMAddress(trimmed); err == nil {
			return norm
		}
	}
	return trimmed
}

const orderCols = `id, tenant_id, project_id, merchant_order_id, idempotency_key,
       checkout_token, fiat_currency, fiat_amount, locked_rate,
       chain, asset, receive_address, expected_amount, paid_amount,
       required_confirmations, redirect_url, notify_url, metadata_json,
       status, version, expires_at, grace_until, paid_at, created_at, updated_at`

const selectOrderSQL = `SELECT ` + orderCols + ` FROM orders`

func scanOrder(rs rowScanner) (*domain.Order, error) {
	var (
		o                                                          domain.Order
		idemp, ch, asset, recvAddr, expAmt, redir, notify, meta    sql.NullString
		fiatAmtStr, lockedRateStr, paidAmtStr, statusStr           string
		paidAt                                                     sql.NullTime
	)
	err := rs.Scan(
		&o.ID, &o.TenantID, &o.ProjectID, &o.MerchantOrderID, &idemp,
		&o.CheckoutToken, &o.FiatCurrency, &fiatAmtStr, &lockedRateStr,
		&ch, &asset, &recvAddr, &expAmt, &paidAmtStr,
		&o.RequiredConfirmations, &redir, &notify, &meta,
		&statusStr, &o.Version, &o.ExpiresAt, &o.GraceUntil, &paidAt,
		&o.CreatedAt, &o.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	o.IdempotencyKey, o.Chain, o.Asset, o.ReceiveAddress = idemp.String, ch.String, asset.String, recvAddr.String
	o.RedirectURL, o.NotifyURL, o.MetadataJSON = redir.String, notify.String, meta.String
	o.Status = domain.OrderStatus(statusStr)
	if paidAt.Valid {
		t := paidAt.Time.UTC()
		o.PaidAt = &t
	}
	if o.FiatAmount, err = decimal.NewFromString(fiatAmtStr); err != nil {
		return nil, err
	}
	if o.LockedRate, err = decimal.NewFromString(lockedRateStr); err != nil {
		return nil, err
	}
	if o.PaidAmount, err = decimal.NewFromString(paidAmtStr); err != nil {
		return nil, err
	}
	if expAmt.Valid && expAmt.String != "" {
		if o.ExpectedAmount, err = decimal.NewFromString(expAmt.String); err != nil {
			return nil, err
		}
	}
	return &o, nil
}

func (q *repo) CreateOrder(ctx context.Context, o *domain.Order) error {
	_, err := q.w.ExecContext(ctx, `
		INSERT INTO orders (`+orderCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, o.TenantID, o.ProjectID, o.MerchantOrderID, nullString(o.IdempotencyKey),
		o.CheckoutToken, o.FiatCurrency, o.FiatAmount.String(), o.LockedRate.String(),
		nullString(o.Chain), nullString(o.Asset), nullString(canonicalAddr(o.ReceiveAddress)),
		nullDecimal(o.ExpectedAmount), o.PaidAmount.String(),
		o.RequiredConfirmations, nullString(o.RedirectURL), nullString(o.NotifyURL), nullString(o.MetadataJSON),
		string(o.Status), o.Version, o.ExpiresAt.UTC(), o.GraceUntil.UTC(), nullTimeUTC(o.PaidAt),
		o.CreatedAt.UTC(), o.UpdatedAt.UTC(),
	)
	if err != nil && isUniqueConstraint(err) {
		return fmt.Errorf("%w: %v", domain.ErrConflict, err)
	}
	return err
}

func (q *repo) GetOrderByID(ctx context.Context, tenantID, id string) (*domain.Order, error) {
	return scanOrder(q.r.QueryRowContext(ctx, selectOrderSQL+` WHERE tenant_id = ? AND id = ?`, tenantID, id))
}

func (q *repo) GetOrderByCheckoutToken(ctx context.Context, token string) (*domain.Order, error) {
	return scanOrder(q.r.QueryRowContext(ctx, selectOrderSQL+` WHERE checkout_token = ?`, token))
}

func (q *repo) GetOrderByIdempotencyKey(ctx context.Context, projectID, key string) (*domain.Order, error) {
	return scanOrder(q.r.QueryRowContext(ctx, selectOrderSQL+` WHERE project_id = ? AND idempotency_key = ?`, projectID, key))
}

func (q *repo) UpdateOrderWithVersion(ctx context.Context, o *domain.Order) error {
	res, err := q.w.ExecContext(ctx, `
		UPDATE orders
		SET chain = ?, asset = ?, receive_address = ?, expected_amount = ?,
		    paid_amount = ?, required_confirmations = ?, status = ?,
		    paid_at = ?, updated_at = ?, version = version + 1
		WHERE tenant_id = ? AND id = ? AND version = ?`,
		nullString(o.Chain), nullString(o.Asset), nullString(canonicalAddr(o.ReceiveAddress)),
		nullDecimal(o.ExpectedAmount), o.PaidAmount.String(), o.RequiredConfirmations,
		string(o.Status), nullTimeUTC(o.PaidAt), o.UpdatedAt.UTC(),
		o.TenantID, o.ID, o.Version,
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("%w: %v", domain.ErrConflict, err)
		}
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return domain.ErrOptimisticLock
	}
	o.Version++
	return nil
}

func (q *repo) ListWatchAddresses(ctx context.Context, ch string, now time.Time) ([]string, error) {
	rows, err := q.r.QueryContext(ctx, `
		SELECT DISTINCT receive_address
		FROM orders
		WHERE chain = ?
		  AND receive_address IS NOT NULL AND receive_address != ''
		  AND (status IN ('pending', 'detected', 'confirming', 'underpaid')
		       OR (status = 'expired' AND grace_until >= ?))`,
		ch, now.UTC(),
	)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(rs rowScanner) (string, error) {
		var addr string
		return addr, rs.Scan(&addr)
	})
}

// UpsertChainTransaction persists or updates an on-chain transaction while strictly protecting
// already-bound order_id and match_status against re-scan overwrites (double-spend defense).
func (q *repo) UpsertChainTransaction(ctx context.Context, tx *domain.ChainTransaction) error {
	_, err := q.w.ExecContext(ctx, `
		INSERT INTO chain_transactions (
			id, tenant_id, project_id, order_id, match_status,
			chain, asset, tx_hash, log_index, block_number, block_hash,
			from_address, to_address, amount, confirmations, is_reorged, detected_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chain, tx_hash, log_index) DO UPDATE SET
			order_id = CASE
				WHEN chain_transactions.order_id IS NOT NULL THEN chain_transactions.order_id
				ELSE excluded.order_id
			END,
			match_status = CASE
				WHEN chain_transactions.order_id IS NOT NULL THEN chain_transactions.match_status
				ELSE excluded.match_status
			END,
			block_number = CASE
				WHEN excluded.block_number > 0 THEN excluded.block_number
				ELSE chain_transactions.block_number
			END,
			block_hash = CASE
				WHEN excluded.block_hash != '' THEN excluded.block_hash
				ELSE chain_transactions.block_hash
			END,
			confirmations = excluded.confirmations,
			is_reorged = excluded.is_reorged`,
		tx.ID, tx.TenantID, nullString(tx.ProjectID), tx.OrderID, string(tx.MatchStatus),
		tx.Chain, tx.Asset, tx.TxHash, tx.LogIndex, tx.BlockNumber, tx.BlockHash,
		canonicalAddr(tx.FromAddress), canonicalAddr(tx.ToAddress), tx.Amount.String(),
		tx.Confirmations, tx.IsReorged, tx.DetectedAt.UTC(),
	)
	return err
}

func (q *repo) EnqueueWebhook(ctx context.Context, d *domain.WebhookDelivery) error {
	_, err := q.w.ExecContext(ctx, `
		INSERT INTO webhook_deliveries (
			id, tenant_id, order_id, event_type, target_url, payload,
			status, attempt_count, next_retry_at, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.TenantID, d.OrderID, d.EventType, d.TargetURL, d.Payload,
		string(d.Status), d.AttemptCount, d.NextRetryAt.UTC(), d.CreatedAt.UTC(),
	)
	return err
}

func (q *repo) GetScannerCursor(ctx context.Context, ch string) (uint64, bool, error) {
	var block uint64
	err := q.r.QueryRowContext(ctx, `SELECT last_scanned_block FROM scanner_cursors WHERE chain = ?`, ch).Scan(&block)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return block, err == nil, err
}

func (q *repo) UpsertScannerCursor(ctx context.Context, ch string, block uint64) error {
	_, err := q.w.ExecContext(ctx, `
		INSERT INTO scanner_cursors (chain, last_scanned_block, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(chain) DO UPDATE SET
			last_scanned_block = excluded.last_scanned_block,
			updated_at = CURRENT_TIMESTAMP`,
		ch, block,
	)
	return err
}

func (q *repo) CreateAdminSession(ctx context.Context, sess *domain.AdminSession) error {
	_, err := q.w.ExecContext(ctx, `
		INSERT INTO admin_sessions (id, user_id, csrf_token, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		sess.ID, sess.UserID, sess.CSRFToken, sess.ExpiresAt.UTC(), sess.CreatedAt.UTC(),
	)
	return err
}

func (q *repo) GetAdminSession(ctx context.Context, sessionID string) (*domain.AdminSession, error) {
	var s domain.AdminSession
	err := q.r.QueryRowContext(ctx, `
		SELECT id, user_id, csrf_token, expires_at, created_at
		FROM admin_sessions WHERE id = ?`, sessionID,
	).Scan(&s.ID, &s.UserID, &s.CSRFToken, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (q *repo) DeleteAdminSession(ctx context.Context, sessionID string) error {
	_, err := q.w.ExecContext(ctx, `DELETE FROM admin_sessions WHERE id = ?`, sessionID)
	return err
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullDecimal(d decimal.Decimal) sql.NullString {
	if d.IsZero() {
		return sql.NullString{}
	}
	return sql.NullString{String: d.String(), Valid: true}
}

func nullTimeUTC(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC()
}

func isUniqueConstraint(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "unique constraint failed")
}
