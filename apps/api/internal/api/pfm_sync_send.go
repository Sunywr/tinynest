package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type pfmAccountBinding struct {
	ID    int64
	Owner int64
	Kind  string
}

// resolvePFMAccount checks both ends of the binding, including ownership.
// A renamed account stays linked; a reassigned account requires review.
func resolvePFMAccount(ctx context.Context, tx *sql.Tx, household string, id *string) (pfmAccountBinding, error) {
	var account pfmAccountBinding
	if id == nil {
		return account, errPFMSyncUnmapped
	}
	local, err := loadActiveAccount(ctx, tx, household, *id)
	if errors.Is(err, sql.ErrNoRows) {
		return account, errPFMSyncUnmapped
	}
	if err != nil {
		return account, err
	}
	account.Kind = local.Kind
	account.ID, err = toPFMBinding(ctx, tx, household, account.Kind, id)
	if err != nil {
		return account, err
	}
	owner, err := toPFMBinding(ctx, tx, household, "member", nullPtr(local.Owner))
	if err != nil {
		return account, err
	}
	query := `SELECT owner_id FROM pfm.cash_account WHERE id=? AND enabled=1 FOR UPDATE`
	if account.Kind == "credit" {
		query = `SELECT owner_id_id FROM pfm.account_creditcard WHERE id=? AND (status IS NULL OR status IN (0,1)) FOR UPDATE`
	}
	err = tx.QueryRowContext(ctx, query, account.ID).Scan(&account.Owner)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && account.Owner != owner) {
		return account, errPFMSyncUnmapped
	}
	return account, err
}

func pfmDecimalAmount(minor int64) string {
	return fmt.Sprintf("%d.%02d", minor/100, minor%100)
}

func insertPFMTransfer(ctx context.Context, tx *sql.Tx, household, transactionID string, event pfmLedgerEvent, requireChoice bool) ([]int64, error) {
	if event.Currency != "CNY" || event.AmountMinor <= 0 || !validDate(event.OccurredOn) {
		return nil, errPFMSyncUnsupported
	}
	source, err := resolvePFMAccount(ctx, tx, household, event.AccountID)
	if err != nil {
		return nil, err
	}
	destination, err := resolvePFMAccount(ctx, tx, household, event.ToAccountID)
	if err != nil {
		return nil, err
	}
	if destination.Kind == "credit" {
		id, err := insertPFMCreditRepayment(ctx, tx, household, transactionID, event, source, destination, requireChoice)
		return []int64{id}, err
	}
	if source.Kind != "cash" || destination.Kind != "cash" || source.ID == destination.ID {
		return nil, errPFMSyncUnsupported
	}
	if err := ensurePFMCashAvailable(ctx, tx, source.ID, event.AmountMinor); err != nil {
		return nil, err
	}
	var category int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM pfm.account_category
		WHERE UPPER(name)='CASH_TRANSFER' ORDER BY id LIMIT 1`).Scan(&category)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errPFMSyncUnmapped
	}
	if err != nil {
		return nil, err
	}
	transferID := newID("tn")
	amount := pfmDecimalAmount(event.AmountMinor)
	parts := []struct {
		account         pfmAccountBinding
		income, expense any
	}{
		{account: source, expense: amount},
		{account: destination, income: amount},
	}
	ids := make([]int64, 0, len(parts))
	for _, part := range parts {
		result, err := tx.ExecContext(ctx, `INSERT INTO pfm.account_account
			(account_date,account_type_id,income,expenditure,is_cash,owner_id_id,description,remark,cash_account_id,transfer_id)
			VALUES(CONCAT(?, ' 12:00:00'),?,?,?,1,?,?,?, ?, ?)`,
			event.OccurredOn, category, part.income, part.expense, part.account.Owner, derefString(event.Note), "账户间转账", part.account.ID, transferID)
		if err != nil {
			return nil, err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func ensurePFMCashAvailable(ctx context.Context, tx *sql.Tx, id, amount int64) error {
	var available int64
	err := tx.QueryRowContext(ctx, `SELECT CAST(ROUND((a.opening_balance+COALESCE(
		(SELECT SUM(COALESCE(t.income,0)-COALESCE(t.expenditure,0))
		FROM pfm.account_account t WHERE t.cash_account_id=a.id),0))*100) AS SIGNED)
		FROM pfm.cash_account a WHERE a.id=?`, id).Scan(&available)
	if err != nil {
		return err
	}
	if available < amount {
		return errPFMSyncConflict
	}
	return nil
}

func changePFMCashTransfer(ctx context.Context, tx *sql.Tx, event pfmPendingEvent, posting pfmLedgerEvent) error {
	handled, err := reversePFMCreditRepayment(ctx, tx, event.household, event.previous, 0)
	if err != nil {
		return err
	}
	if handled {
		return replacePFMTransfer(ctx, tx, event, posting)
	}
	rows, err := tx.QueryContext(ctx, `SELECT a.id,a.transfer_id
		FROM pfm_sync_links l JOIN pfm.account_account a ON a.id=l.pfm_row_id
		JOIN pfm_sync_bindings b ON b.household_id=l.household_id AND b.kind='member' AND b.pfm_id=a.owner_id_id
		WHERE l.household_id=? AND l.transaction_id=? AND a.transfer_id IS NOT NULL
		  AND a.cash_account_id IS NOT NULL AND a.credit_card_id IS NULL AND a.debt_id IS NULL
		ORDER BY a.id FOR UPDATE`, event.household, event.previous)
	if err != nil {
		return err
	}
	var ids []int64
	var transfer string
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			rows.Close()
			return err
		}
		if transfer != "" && key != transfer {
			rows.Close()
			return errPFMSyncConflict
		}
		transfer = key
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(ids) != 2 {
		return errPFMSyncConflict
	}
	var activeRows int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pfm.account_account
		WHERE transfer_id=?`, transfer).Scan(&activeRows); err != nil {
		return err
	}
	if activeRows != 2 {
		return errPFMSyncConflict
	}
	for _, id := range ids {
		var pending bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pfm.tinynest_sync_outbox
			WHERE row_id=? AND delivered_at IS NULL)`, id).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return errPFMSyncConflict
		}
		var dependent bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pfm.account_accountlabel WHERE account_id_id=?)
			OR EXISTS(SELECT 1 FROM pfm.account_account WHERE refund_of_id=? OR historical_parent_id=?)`,
			id, id, id).Scan(&dependent); err != nil {
			return err
		}
		if dependent {
			return errPFMSyncConflict
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_account WHERE id=?`, id); err != nil {
			return err
		}
	}
	return replacePFMTransfer(ctx, tx, event, posting)
}

func replacePFMTransfer(ctx context.Context, tx *sql.Tx, event pfmPendingEvent, posting pfmLedgerEvent) error {
	if event.operation == "reverse" {
		return nil
	}
	ids, err := insertPFMTransfer(ctx, tx, event.household, event.id, posting, event.requireBillChoice)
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

func lockPFMOrdinaryPosting(ctx context.Context, tx *sql.Tx, household, previous string) (int64, error) {
	var id int64
	var unsupported bool
	err := tx.QueryRowContext(ctx, `SELECT a.id,
		a.transfer_id IS NOT NULL OR a.debt_id IS NOT NULL OR a.invest_id IS NOT NULL
		OR a.stock_account_id IS NOT NULL OR a.refund_of_id IS NOT NULL
		OR a.historical_parent_id IS NOT NULL OR a.presale_id IS NOT NULL OR a.asset_id IS NOT NULL
		OR COALESCE(a.entry_mode,'')='historical'
		FROM pfm_sync_links l JOIN pfm.account_account a ON a.id=l.pfm_row_id
		JOIN pfm_sync_bindings b ON b.household_id=l.household_id AND b.kind='member' AND b.pfm_id=a.owner_id_id
		WHERE l.household_id=? AND l.transaction_id=? FOR UPDATE`, household, previous).Scan(&id, &unsupported)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errPFMSyncConflict
	}
	if err != nil {
		return 0, err
	}
	if unsupported {
		return 0, errPFMSyncUnsupported
	}
	var remoteEdit, children bool
	if err := tx.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM pfm.tinynest_sync_outbox WHERE row_id=? AND delivered_at IS NULL),
		EXISTS(SELECT 1 FROM pfm.account_account WHERE refund_of_id=? OR historical_parent_id=?)`,
		id, id, id).Scan(&remoteEdit, &children); err != nil {
		return 0, err
	}
	if remoteEdit || children {
		return 0, errPFMSyncConflict
	}
	return id, nil
}

// insertPFMOrdinary writes a mapped standalone account row. It accepts only a
// validated local ledger event, inside a transaction with echo capture disabled.
func insertPFMOrdinary(ctx context.Context, tx *sql.Tx, household string, event pfmLedgerEvent) (int64, error) {
	if (event.Type != "income" && event.Type != "expense") ||
		event.Currency != "CNY" || event.AmountMinor <= 0 || !validDate(event.OccurredOn) {
		return 0, errPFMSyncUnsupported
	}
	account, err := resolvePFMAccount(ctx, tx, household, event.AccountID)
	if err != nil {
		return 0, err
	}
	if event.MemberID != nil {
		member, err := toPFMBinding(ctx, tx, household, "member", event.MemberID)
		if err != nil {
			return 0, err
		}
		if member != account.Owner {
			return 0, errPFMSyncUnmapped
		}
	}
	category, err := toPFMBinding(ctx, tx, household, event.Type+"_category", event.CategoryID)
	if err != nil {
		return 0, err
	}
	var cash, card, income, expense any
	if account.Kind == "cash" {
		cash = account.ID
	} else {
		if event.Type != "expense" {
			return 0, errPFMSyncUnsupported
		}
		card = account.ID
	}
	if event.Type == "income" {
		income = pfmDecimalAmount(event.AmountMinor)
	} else {
		expense = pfmDecimalAmount(event.AmountMinor)
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO pfm.account_account
		(account_date,account_type_id,income,expenditure,is_cash,owner_id_id,description,remark,cash_account_id,credit_card_id)
		VALUES(CONCAT(?, ' 12:00:00'),?,?,?,?,?,?,'',?,?)`,
		event.OccurredOn, category, income, expense, account.Kind == "cash", account.Owner, derefString(event.Note), cash, card)
	if err != nil {
		return 0, err
	}
	return result.LastInsertId()
}
