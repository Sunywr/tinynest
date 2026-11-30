package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type pfmPendingEvent struct {
	sequence                           int64
	household, operation, id, previous string
	owner, row                         int64
	payload                            []byte
	requireBillChoice                  bool
}

// RunPFMSyncBatch drains bounded queues on an operator-only connection to the
// shared MySQL instance. Ledger writes, links, and acknowledgments commit
// together across the two InnoDB schemas.
func (a *API) RunPFMSyncBatch(ctx context.Context, limit int) (int, error) {
	if !a.DB.IsMySQL() || limit < 1 || limit > 1000 {
		return 0, errors.New("PFM 同步要求共享 MySQL 且批次为 1–1000")
	}
	conn, err := a.DB.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var locked int
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK('tinynest-pfm-sync', 0)`).Scan(&locked); err != nil {
		return 0, err
	}
	if locked != 1 {
		return 0, nil
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `SELECT RELEASE_LOCK('tinynest-pfm-sync')`)
	var ambiguousOwner bool
	if err := conn.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT b.pfm_id FROM pfm_sync_bindings b
		JOIN pfm_sync_households h ON h.household_id=b.household_id AND h.enabled=1
		WHERE b.kind='member' GROUP BY b.pfm_id HAVING COUNT(*)>1
	)`).Scan(&ambiguousOwner); err != nil {
		return 0, err
	}
	if ambiguousOwner {
		return 0, errPFMSyncConflict
	}
	if _, err := conn.ExecContext(ctx, `SET @tinynest_sync_apply=1`); err != nil {
		return 0, err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `SET @tinynest_sync_apply=NULL`)
	count := 0
	for _, incoming := range []bool{true, false} {
		for i := 0; i < limit; i++ {
			handled, err := a.syncOnePFMEvent(ctx, conn, incoming)
			if err != nil {
				return count, err
			}
			if !handled {
				break
			}
			count++
		}
	}
	return count, nil
}

func (a *API) syncOnePFMEvent(ctx context.Context, conn *sql.Conn, incoming bool) (bool, error) {
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var event pfmPendingEvent
	if incoming {
		err = tx.QueryRowContext(ctx, `
			SELECT o.sequence_no,b.household_id,o.owner_id,o.row_id,o.operation,o.payload_json
			FROM pfm.tinynest_sync_outbox o
			JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=o.owner_id
			JOIN pfm_sync_households h ON h.household_id=b.household_id AND h.enabled=1
			WHERE o.delivered_at IS NULL AND (o.error_code IS NULL OR o.retry_at<=UTC_TIMESTAMP(6))
			  AND NOT EXISTS(SELECT 1 FROM pfm.tinynest_sync_outbox earlier
				WHERE earlier.owner_id=o.owner_id AND earlier.row_id=o.row_id
				  AND earlier.sequence_no<o.sequence_no AND earlier.delivered_at IS NULL)
			ORDER BY o.sequence_no LIMIT 1 FOR UPDATE`).Scan(&event.sequence, &event.household,
			&event.owner, &event.row, &event.operation, &event.payload)
	} else {
		err = tx.QueryRowContext(ctx, `
			SELECT o.sequence_no,o.household_id,o.operation,o.transaction_id,COALESCE(o.previous_id,''),o.payload_json,
				COALESCE(o.error_code='bill_required',0)
			FROM pfm_sync_outbox o JOIN pfm_sync_households h ON h.household_id=o.household_id AND h.enabled=1
			WHERE o.delivered_at IS NULL AND (o.error_code IS NULL OR o.retry_at<=UTC_TIMESTAMP(6))
			  AND NOT EXISTS(SELECT 1 FROM pfm_sync_outbox earlier
				WHERE earlier.household_id=o.household_id AND earlier.transaction_id=o.previous_id
				  AND earlier.sequence_no<o.sequence_no AND earlier.delivered_at IS NULL)
			ORDER BY o.sequence_no LIMIT 1 FOR UPDATE`).Scan(&event.sequence, &event.household, &event.operation,
			&event.id, &event.previous, &event.payload, &event.requireBillChoice)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if incoming {
		err = a.receivePFMPosting(ctx, tx, event.household, event.sequence, event.owner, event.row, event.operation, event.payload)
	} else {
		err = sendPFMPosting(ctx, tx, event)
	}
	if err != nil {
		var code string
		var candidates any
		switch {
		case errors.Is(err, errPFMSyncConflict):
			code = "conflict"
		case errors.Is(err, errPFMSyncUnmapped):
			code = "unmapped"
		case errors.Is(err, errPFMSyncUnsupported):
			code = "unsupported"
		case errors.Is(err, errPFMSyncBillRequired):
			code = "bill_required"
			var choices *pfmBillRequired
			if errors.As(err, &choices) {
				data, err := json.Marshal(choices.Candidates)
				if err != nil {
					return false, err
				}
				candidates = string(data)
			}
		default:
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			code = "retry"
		}
		// A failed integration may have executed writes before finding a
		// conflict. Always undo those before persisting the diagnostic.
		if err := tx.Rollback(); err != nil {
			return false, err
		}
		query := `UPDATE pfm_sync_outbox SET error_code=?,bill_candidates_json=?,
			retry_at=IF(?,UTC_TIMESTAMP(6)+INTERVAL 5 MINUTE,NULL) WHERE sequence_no=? AND delivered_at IS NULL`
		retry := code == "unmapped" || code == "bill_required" || code == "retry"
		if incoming {
			query = `UPDATE pfm.tinynest_sync_outbox SET error_code=?,
				retry_at=IF(?,UTC_TIMESTAMP(6)+INTERVAL 5 MINUTE,NULL) WHERE sequence_no=? AND delivered_at IS NULL`
			_, err := conn.ExecContext(ctx, query, code, retry, event.sequence)
			return err == nil, err
		}
		_, err := conn.ExecContext(ctx, query, code, candidates, retry, event.sequence)
		return err == nil, err
	}
	query := `UPDATE pfm_sync_outbox SET delivered_at=UTC_TIMESTAMP(6),error_code=NULL,retry_at=NULL,bill_candidates_json=NULL WHERE sequence_no=?`
	if incoming {
		query = `UPDATE pfm.tinynest_sync_outbox SET delivered_at=UTC_TIMESTAMP(6),error_code=NULL,retry_at=NULL WHERE sequence_no=?`
	}
	if _, err := tx.ExecContext(ctx, query, event.sequence); err != nil {
		return false, err
	}
	err = tx.Commit()
	return err == nil, err
}

func sendPFMPosting(ctx context.Context, tx *sql.Tx, event pfmPendingEvent) error {
	var posting pfmLedgerEvent
	if err := json.Unmarshal(event.payload, &posting); err != nil {
		return err
	}
	if posting.Type == "transfer" && event.operation != "create" {
		return changePFMCashTransfer(ctx, tx, event, posting)
	}
	if event.operation == "create" {
		var ids []int64
		var err error
		if posting.Type == "transfer" {
			ids, err = insertPFMTransfer(ctx, tx, event.household, event.id, posting, event.requireBillChoice)
		} else {
			var id int64
			id, err = insertPFMOrdinary(ctx, tx, event.household, posting)
			ids = []int64{id}
		}
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `INSERT INTO pfm_sync_links
				(household_id,pfm_row_id,transaction_id) VALUES(?,?,?)`, event.household, id, event.id); err != nil {
				return err
			}
		}
		return nil
	}
	oldID, err := lockPFMOrdinaryPosting(ctx, tx, event.household, event.previous)
	if err != nil {
		return err
	}
	switch event.operation {
	case "correct":
		staged, err := insertPFMOrdinary(ctx, tx, event.household, posting)
		if err != nil {
			return err
		}
		var ownersMatch bool
		if err := tx.QueryRowContext(ctx, `SELECT a.owner_id_id=s.owner_id_id
			FROM pfm.account_account a JOIN pfm.account_account s ON s.id=? WHERE a.id=?`,
			staged, oldID).Scan(&ownersMatch); err != nil {
			return err
		}
		if !ownersMatch {
			return errPFMSyncUnmapped
		}
		if _, err := tx.ExecContext(ctx, `UPDATE pfm.account_account a
			JOIN pfm.account_account s ON s.id=?
			SET a.account_date=s.account_date,a.account_type_id=s.account_type_id,
			    a.income=s.income,a.expenditure=s.expenditure,a.is_cash=s.is_cash,
			    a.description=s.description,a.cash_account_id=s.cash_account_id,a.credit_card_id=s.credit_card_id
			WHERE a.id=? AND a.owner_id_id=s.owner_id_id`, staged, oldID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_account WHERE id=?`, staged); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE pfm_sync_links SET transaction_id=?
			WHERE household_id=? AND pfm_row_id=?`, event.id, event.household, oldID)
	case "reverse":
		if _, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_accountlabel WHERE account_id_id=?`, oldID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM pfm.account_account WHERE id=?`, oldID)
	default:
		return errPFMSyncUnsupported
	}
	return err
}
