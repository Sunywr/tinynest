package api

import (
	"context"
	"database/sql"
	"encoding/json"

	"tinynest/api/internal/ledger"
)

type pfmLedgerEvent struct {
	BillDueOn     string  `json:"bill_due_on,omitempty"`
	Type          string  `json:"type"`
	DiscountMinor int64   `json:"discount_minor,omitempty"`
	AmountMinor   int64   `json:"amount_minor"`
	Currency      string  `json:"currency"`
	OccurredOn    string  `json:"occurred_on"`
	CategoryID    *string `json:"category_id"`
	AccountID     *string `json:"account_id"`
	ToAccountID   *string `json:"to_account_id"`
	MemberID      *string `json:"member_id"`
	Note          *string `json:"note"`
}

// enqueuePFMLedgerEvent snapshots a user-created transaction in its writing
// transaction. A later correction must not alter the original event payload.
func enqueuePFMLedgerEvent(ctx context.Context, tx *sql.Tx, householdID, operation, id, previousID string) error {
	var enabled bool
	if err := tx.QueryRowContext(ctx, `
		SELECT enabled FROM pfm_sync_households WHERE household_id=?`, householdID).Scan(&enabled); err != nil {
		if err == sql.ErrNoRows {
			return nil
		}
		return err
	}
	if !enabled {
		return nil
	}

	if previousID != "" {
		// Fold edits of undelivered events. In particular, a repayment that
		// still awaits a bill can be corrected or withdrawn without first
		// booking the superseded amount on the PFM side.
		var pendingSequence int64
		var pendingOp string
		var pendingPrevious sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT sequence_no,operation,previous_id FROM pfm_sync_outbox
			WHERE household_id=? AND transaction_id=? AND delivered_at IS NULL
			  AND operation IN ('create','correct') ORDER BY sequence_no DESC LIMIT 1`,
			householdID, previousID).Scan(&pendingSequence, &pendingOp, &pendingPrevious)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil {
			result, err := tx.ExecContext(ctx, `UPDATE pfm_sync_outbox
				SET delivered_at=CURRENT_TIMESTAMP,error_code='cancelled',retry_at=NULL,bill_candidates_json=NULL
				WHERE household_id=? AND sequence_no=? AND delivered_at IS NULL`, householdID, pendingSequence)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n == 1 {
				if pendingOp == "create" && operation == "reverse" {
					return nil
				}
				previousID = pendingPrevious.String
				if operation == "correct" {
					operation = pendingOp
				}
			}
		}
	}
	if previousID != "" {
		var tracked int
		if err := tx.QueryRowContext(ctx, `
			SELECT 1 FROM pfm_sync_outbox
			WHERE household_id=? AND transaction_id=? AND operation IN ('create','correct')
			UNION ALL SELECT 1 FROM pfm_sync_links WHERE household_id=? AND transaction_id=?
			UNION ALL SELECT 1 FROM pfm_sync_inbox WHERE household_id=? AND transaction_id=? LIMIT 1
		`, householdID, previousID, householdID, previousID, householdID, previousID).Scan(&tracked); err != nil {
			if err == sql.ErrNoRows {
				return nil
			}
			return err
		}
	}

	var event pfmLedgerEvent
	var category, account, destination, member, note sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT type,amount_minor,currency,occurred_on,category_id,account_id,to_account_id,member_id,note
		FROM transactions WHERE household_id=? AND id=?
	`, householdID, id).Scan(&event.Type, &event.AmountMinor, &event.Currency, &event.OccurredOn,
		&category, &account, &destination, &member, &note); err != nil {
		return err
	}
	event.CategoryID, event.AccountID, event.ToAccountID = nullPtr(category), nullPtr(account), nullPtr(destination)
	event.MemberID, event.Note = nullPtr(member), nullPtr(note)
	if event.Type == "transfer" {
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(SUBSTR(l.memo,17,10)),'')
			FROM transactions t JOIN journal_lines l ON l.entry_id=t.entry_id
			WHERE t.household_id=? AND t.id=? AND l.memo LIKE 'bill:%'`,
			householdID, id).Scan(&event.BillDueOn); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(l.credit_minor),0)
			FROM transactions t JOIN journal_lines l ON l.entry_id=t.entry_id
			WHERE t.household_id=? AND t.id=? AND l.account_code=?`,
			householdID, id, ledger.SubjRepaymentDiscount).Scan(&event.DiscountMinor); err != nil {
			return err
		}
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO pfm_sync_outbox(household_id,operation,transaction_id,previous_id,payload_json)
		VALUES(?,?,?,NULLIF(?,''),?)
	`, householdID, operation, id, previousID, string(payload))
	return err
}
