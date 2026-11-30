package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
)

// receivePFMPosting resolves one PFM row event and updates its identity link in
// the same transaction as the TinyNest ledger. Corrections to pre-sync history
// are acknowledged without introducing that history into the new sync stream.
func (a *API) receivePFMPosting(ctx context.Context, tx *sql.Tx, household string, sequence, owner, rowID int64, operation string, payload []byte) error {
	var posting pfmPosting
	if err := json.Unmarshal(payload, &posting); err != nil {
		return err
	}
	if posting.RowID != rowID || posting.OwnerID != owner {
		return errPFMSyncConflict
	}
	if _, err := fromPFMBinding(ctx, tx, household, "member", owner); err != nil {
		return err
	}
	if posting.OldTransferID != nil &&
		(posting.TransferID == nil || *posting.TransferID != *posting.OldTransferID) {
		return errPFMSyncConflict
	}
	if posting.TransferID != nil {
		return a.receivePFMCashTransfer(ctx, tx, household, sequence, operation, posting)
	}
	event := pfmInboundEvent{ID: "pfm:" + strconv.FormatInt(sequence, 10), Operation: operation}
	err := tx.QueryRowContext(ctx, `SELECT transaction_id FROM pfm_sync_links
		WHERE household_id=? AND pfm_row_id=? FOR UPDATE`, household, rowID).Scan(&event.PreviousID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if operation == "create" && event.PreviousID != "" {
		return errPFMSyncConflict
	}
	if operation != "create" && event.PreviousID == "" {
		return nil
	}
	if posting.OldDebtID != nil &&
		(posting.DebtID == nil || *posting.OldDebtID != *posting.DebtID) {
		return errPFMSyncConflict
	}
	var correctRepayment bool
	if operation != "create" && posting.DebtID != nil {
		if operation == "correct" {
			var valid bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(
				SELECT 1 FROM pfm_sync_repayments r JOIN pfm.account_account a ON a.id=r.pfm_row_id
				WHERE r.household_id=? AND r.pfm_row_id=? AND r.debt_id=? AND a.debt_id=r.debt_id
				  AND NOT EXISTS(SELECT 1 FROM pfm.account_accountlabel l WHERE l.account_id_id=a.id)
			)`, household, rowID, posting.DebtID).Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return errPFMSyncConflict
			}
			correctRepayment = true
		}
		handled, err := reversePFMCreditRepayment(ctx, tx, household, event.PreviousID, sequence)
		if err != nil {
			return err
		}
		if !handled {
			return errPFMSyncConflict
		}
	}
	if operation != "reverse" {
		if posting.DebtID != nil && posting.CashID != nil {
			event.Ledger, err = posting.repaymentEvent(ctx, tx, household)
		} else {
			event.Ledger, err = posting.ordinaryEvent(ctx, tx, household)
		}
		if errors.Is(err, errPFMSyncUnsupported) && operation == "create" {
			return nil
		}
		if err != nil {
			return err
		}
	}
	localID, err := a.applyPFMInbound(ctx, tx, household, event)
	if err != nil {
		return err
	}
	if correctRepayment {
		if _, err := tx.ExecContext(ctx, `INSERT INTO pfm_sync_bill_choices(household_id,transaction_id,pfm_debt_id)
			VALUES(?,?,?)`, household, localID, posting.DebtID); err != nil {
			return err
		}
		ids, err := insertPFMTransfer(ctx, tx, household, localID, event.Ledger, false)
		if err != nil {
			return err
		}
		if len(ids) != 1 {
			return errPFMSyncConflict
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO pfm_sync_links(household_id,pfm_row_id,transaction_id)
			VALUES(?,?,?)`, household, ids[0], localID)
		return err
	}
	if operation == "create" {
		if posting.DebtID != nil {
			if err := registerNativePFMRepayment(ctx, tx, household, posting); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO pfm_sync_links
			(household_id,pfm_row_id,transaction_id) VALUES(?,?,?)`, household, rowID, localID)
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE pfm_sync_links SET transaction_id=?
		WHERE household_id=? AND pfm_row_id=? AND transaction_id=?`, localID, household, rowID, event.PreviousID)
	return err
}

func (a *API) receivePFMCashTransfer(ctx context.Context, tx *sql.Tx, household string, sequence int64, operation string, first pfmPosting) error {
	var partnerSequence int64
	var partnerJSON []byte
	err := tx.QueryRowContext(ctx, `SELECT o.sequence_no,o.payload_json
		FROM pfm.tinynest_sync_outbox o
		JOIN pfm_sync_bindings b ON b.household_id=? AND b.kind='member' AND b.pfm_id=o.owner_id
		WHERE o.operation=? AND o.row_id<>? AND o.delivered_at IS NULL
		 AND JSON_UNQUOTE(JSON_EXTRACT(o.payload_json,'$.transfer_id'))=?
		ORDER BY o.sequence_no LIMIT 1 FOR UPDATE`, household, operation, first.RowID, *first.TransferID).
		Scan(&partnerSequence, &partnerJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return errPFMSyncConflict
	}
	if err != nil {
		return err
	}
	var partner pfmPosting
	if err := json.Unmarshal(partnerJSON, &partner); err != nil {
		return err
	}
	source, destination := first, partner
	if first.IncomeMinor > 0 {
		source, destination = partner, first
	}
	if source.Special || destination.Special || source.CashID == nil || destination.CashID == nil ||
		source.DebtID != nil || destination.DebtID != nil || source.CardID != nil || destination.CardID != nil ||
		source.ExpenseMinor <= 0 || source.ExpenseMinor != destination.IncomeMinor ||
		source.IncomeMinor != 0 || destination.ExpenseMinor != 0 || source.OccurredOn != destination.OccurredOn {
		return errPFMSyncConflict
	}
	from, err := fromPFMBinding(ctx, tx, household, "cash", *source.CashID)
	if err != nil {
		return err
	}
	to, err := fromPFMBinding(ctx, tx, household, "cash", *destination.CashID)
	if err != nil {
		return err
	}
	member, err := fromPFMBinding(ctx, tx, household, "member", source.OwnerID)
	if err != nil {
		return err
	}
	event := pfmInboundEvent{
		ID: "pfm:transfer:" + strconv.FormatInt(min(sequence, partnerSequence), 10), Operation: operation,
		Ledger: pfmLedgerEvent{Type: "transfer", Currency: "CNY", OccurredOn: source.OccurredOn,
			AccountID: from, ToAccountID: to, MemberID: member, Note: source.Description, AmountMinor: source.ExpenseMinor},
	}
	var ids [2]string
	for index, part := range []pfmPosting{source, destination} {
		err := tx.QueryRowContext(ctx, `SELECT transaction_id FROM pfm_sync_links
			WHERE household_id=? AND pfm_row_id=? FOR UPDATE`, household, part.RowID).Scan(&ids[index])
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	if ids[0] != ids[1] || (operation == "create" && ids[0] != "") {
		return errPFMSyncConflict
	}
	if operation == "create" || ids[0] != "" {
		event.PreviousID = ids[0]
		id, err := a.applyPFMInbound(ctx, tx, household, event)
		if err != nil {
			return err
		}
		for _, part := range []pfmPosting{source, destination} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO pfm_sync_links(household_id,pfm_row_id,transaction_id)
				VALUES(?,?,?) ON DUPLICATE KEY UPDATE transaction_id=?`, household, part.RowID, id, id); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE pfm.tinynest_sync_outbox
		SET delivered_at=UTC_TIMESTAMP(6),error_code=NULL WHERE sequence_no=?`, partnerSequence)
	return err
}
