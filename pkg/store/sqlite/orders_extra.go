package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/openpaygate/openpaygate/pkg/domain"
)

func (q *repo) GetOrderByMerchantOrderID(ctx context.Context, projectID, merchantOrderID string) (*domain.Order, error) {
	return scanOrder(q.r.QueryRowContext(ctx, selectOrderSQL+` WHERE project_id = ? AND merchant_order_id = ?`, projectID, merchantOrderID))
}

func (q *repo) ListOrders(ctx context.Context, tenantID string, limit int) ([]*domain.Order, error) {
	items, _, err := q.ListOrdersFiltered(ctx, tenantID, domain.OrderFilter{Limit: limit})
	return items, err
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (q *repo) ListOrdersFiltered(ctx context.Context, tenantID string, filter domain.OrderFilter) ([]*domain.Order, int, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := max(filter.Offset, 0)

	where := []string{"tenant_id = ?"}
	args := []any{tenantID}
	if pid := strings.TrimSpace(filter.ProjectID); pid != "" {
		where = append(where, "project_id = ?")
		args = append(args, pid)
	}
	if st := strings.TrimSpace(filter.Status); st != "" && st != "all" {
		where = append(where, "status = ?")
		args = append(args, st)
	}
	if search := strings.TrimSpace(filter.Query); search != "" {
		like := "%" + escapeLike(search) + "%"
		where = append(where, "(id LIKE ? ESCAPE '\\' OR merchant_order_id LIKE ? ESCAPE '\\' OR receive_address LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like)
	}
	whereClause := " WHERE " + strings.Join(where, " AND ")

	var total int
	if err := q.r.QueryRowContext(ctx, `SELECT COUNT(1) FROM orders`+whereClause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := q.r.QueryContext(ctx, selectOrderSQL+whereClause+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	out, err := collectRows(rows, scanOrder)
	return out, total, err
}

// ListActiveExpectedAmounts reserves fingerprints across all active, underpaid, and grace-period expired orders.
func (q *repo) ListActiveExpectedAmounts(ctx context.Context, ch, asset, receiveAddress string) ([]decimal.Decimal, error) {
	addr := canonicalAddr(receiveAddress)
	rows, err := q.r.QueryContext(ctx, `
		SELECT expected_amount
		FROM orders
		WHERE chain = ? AND asset = ? AND receive_address = ?
		  AND (status IN ('pending', 'detected', 'confirming', 'underpaid')
		       OR (status = 'expired' AND grace_until >= ?))
		  AND expected_amount IS NOT NULL AND expected_amount != ''`,
		ch, asset, addr, time.Now().UTC(),
	)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(rs rowScanner) (decimal.Decimal, error) {
		var s string
		if err := rs.Scan(&s); err != nil {
			return decimal.Zero, err
		}
		return decimal.NewFromString(s)
	})
}

// FindMatchingOrderForTransfer finds an active or grace-period order matching (chain, asset, receive_address, amount).
// Uses canonical indexed address matching (zero LOWER() full table scan).
func (q *repo) FindMatchingOrderForTransfer(ctx context.Context, ch, asset, receiveAddress string, amount decimal.Decimal, now time.Time) (*domain.Order, error) {
	addr := canonicalAddr(receiveAddress)
	rows, err := q.r.QueryContext(ctx, selectOrderSQL+`
		WHERE chain = ? AND asset = ? AND receive_address = ?
		  AND (status IN ('pending', 'detected', 'confirming', 'underpaid')
		       OR (status = 'expired' AND grace_until >= ?))
		ORDER BY created_at ASC`,
		ch, asset, addr, now.UTC(),
	)
	if err != nil {
		return nil, err
	}
	candidates, err := collectRows(rows, scanOrder)
	if err != nil {
		return nil, err
	}
	for _, o := range candidates {
		if o.ExpectedAmount.Equal(amount) {
			return o, nil
		}
	}
	return nil, domain.ErrNotFound
}

// ExpireOverdueOrders atomically expires up to 200 overdue orders (including underpaid orders past grace_until)
// in a single UPDATE ... RETURNING statement.
func (q *repo) ExpireOverdueOrders(ctx context.Context, now time.Time) ([]*domain.Order, error) {
	ts := now.UTC()
	rows, err := q.w.QueryContext(ctx, `
		UPDATE orders
		SET status = 'expired', updated_at = ?, version = version + 1
		WHERE id IN (
			SELECT id FROM orders
			WHERE (status IN ('created', 'pending') AND expires_at <= ?)
			   OR (status = 'underpaid' AND grace_until <= ?)
			ORDER BY expires_at ASC LIMIT 200
		)
		RETURNING `+orderCols,
		ts, ts, ts,
	)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanOrder)
}

func (q *repo) HasChainTransaction(ctx context.Context, ch, txHash string, logIndex uint32) (bool, error) {
	var cnt int
	err := q.r.QueryRowContext(ctx, `
		SELECT COUNT(1) FROM chain_transactions
		WHERE chain = ? AND tx_hash = ? AND log_index = ?`,
		ch, txHash, logIndex,
	).Scan(&cnt)
	return cnt > 0, err
}

func (q *repo) ListTransactionsByOrder(ctx context.Context, orderID string) ([]*domain.ChainTransaction, error) {
	rows, err := q.r.QueryContext(ctx, selectTxSQL+` WHERE order_id = ? ORDER BY detected_at ASC`, orderID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanTx)
}

func (q *repo) ListUnconfirmedTransactions(ctx context.Context, ch string) ([]*domain.ChainTransaction, error) {
	rows, err := q.r.QueryContext(ctx, `
		SELECT t.id, t.tenant_id, t.project_id, t.order_id, t.match_status,
		       t.chain, t.asset, t.tx_hash, t.log_index, t.block_number, t.block_hash,
		       t.from_address, t.to_address, t.amount, t.confirmations, t.is_reorged, t.detected_at
		FROM chain_transactions t
		INNER JOIN orders o ON o.id = t.order_id
		WHERE o.chain = ?
		  AND t.chain = ? AND t.is_reorged = 0
		  AND o.status IN ('detected', 'confirming', 'underpaid')
		ORDER BY t.block_number ASC`, ch, ch,
	)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanTx)
}

func (q *repo) ListUnmatchedTransactions(ctx context.Context, tenantID string, limit int) ([]*domain.ChainTransaction, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := q.r.QueryContext(ctx, selectTxSQL+`
		WHERE tenant_id = ? AND match_status = 'unmatched'
		ORDER BY detected_at DESC LIMIT ?`, tenantID, limit,
	)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, scanTx)
}

func (q *repo) GetChainTransactionByID(ctx context.Context, id string) (*domain.ChainTransaction, error) {
	return scanTx(q.r.QueryRowContext(ctx, selectTxSQL+` WHERE id = ?`, id))
}

const selectTxSQL = `
SELECT id, tenant_id, project_id, order_id, match_status,
       chain, asset, tx_hash, log_index, block_number, block_hash,
       from_address, to_address, amount, confirmations, is_reorged, detected_at
FROM chain_transactions`

func scanTx(rs rowScanner) (*domain.ChainTransaction, error) {
	var (
		t              domain.ChainTransaction
		projID, ordID  sql.NullString
		matchStr, amtS string
		logIdx, blkNum int64
	)
	err := rs.Scan(
		&t.ID, &t.TenantID, &projID, &ordID, &matchStr,
		&t.Chain, &t.Asset, &t.TxHash, &logIdx, &blkNum, &t.BlockHash,
		&t.FromAddress, &t.ToAddress, &amtS, &t.Confirmations, &t.IsReorged, &t.DetectedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.ProjectID = projID.String
	if ordID.Valid {
		v := ordID.String
		t.OrderID = &v
	}
	t.MatchStatus = domain.MatchStatus(matchStr)
	t.LogIndex = uint32(logIdx)
	t.BlockNumber = uint64(blkNum)
	if t.Amount, err = decimal.NewFromString(amtS); err != nil {
		return nil, err
	}
	return &t, nil
}
