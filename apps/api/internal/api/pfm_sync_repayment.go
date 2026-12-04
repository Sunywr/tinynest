package api

import (
	"context"
	"database/sql"
	"errors"
)

var errPFMSyncBillRequired = errors.New("PFM 还款需要指定唯一账单")

type pfmBillCandidate struct {
	ID        string `json:"id"`
	DueOn     string `json:"due_on"`
	Remaining int64  `json:"remaining_minor"`
}

type pfmBillRequired struct {
	Candidates []pfmBillCandidate
}

func (e *pfmBillRequired) Error() string { return errPFMSyncBillRequired.Error() }
func (e *pfmBillRequired) Unwrap() error { return errPFMSyncBillRequired }

// A cash-to-card transfer can be mirrored automatically when exactly one
// eligible bill exists. Ambiguous payments stay queued for allocation.
func insertPFMCreditRepayment(ctx context.Context, tx *sql.Tx, household, transactionID string, posting pfmLedgerEvent, cash, card pfmAccountBinding, requireChoice bool) (int64, error) {
	if cash.Kind != "cash" || card.Kind != "credit" || cash.Owner != card.Owner {
		return 0, errPFMSyncUnmapped
	}
	if requireChoice {
		return 0, pfmBillChoices(ctx, tx, card, posting.AmountMinor, posting.BillDueOn)
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.id, CAST(d.debt_amount AS CHAR),
		CAST(ROUND(COALESCE(NULLIF(GREATEST(d.debt_per_cycle,0),0),d.debt_amount,0)*100) AS SIGNED)
		FROM pfm.account_debt d JOIN pfm.account_debtcategory c ON c.id=d.debt_type_id
		WHERE d.owner_id_id=? AND d.credit_card_id=? AND d.status=0
          AND (NULLIF(?,'') IS NULL OR DATE(d.repayment_deadline)=?)
		  AND d.id=COALESCE((SELECT b.pfm_debt_id FROM pfm_sync_bill_choices b
			WHERE b.household_id=? AND b.transaction_id=?), d.id)
		  AND (LOWER(COALESCE(c.name,''))='credit_card' OR c.display_name='信用卡')
		  AND COALESCE(NULLIF(GREATEST(d.debt_per_cycle,0),0),d.debt_amount,0)>0
		ORDER BY d.id LIMIT 2 FOR UPDATE`, card.Owner, card.ID, posting.BillDueOn, posting.BillDueOn, household, transactionID)
	if err != nil {
		return 0, err
	}
	var bill, remaining int64
	var previous sql.NullString
	if !rows.Next() {
		err := rows.Err()
		rows.Close()
		if err != nil {
			return 0, err
		}
		return 0, pfmBillChoices(ctx, tx, card, posting.AmountMinor, posting.BillDueOn)
	}
	if err := rows.Scan(&bill, &previous, &remaining); err != nil {
		rows.Close()
		return 0, err
	}
	ambiguous := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	if ambiguous || posting.AmountMinor > remaining {
		return 0, pfmBillChoices(ctx, tx, card, posting.AmountMinor, posting.BillDueOn)
	}
	if posting.DiscountMinor < 0 || posting.DiscountMinor > posting.AmountMinor {
		return 0, errPFMSyncUnsupported
	}
	cashPaid := posting.AmountMinor - posting.DiscountMinor
	if cashPaid > 0 {
		if err := ensurePFMCashAvailable(ctx, tx, cash.ID, cashPaid); err != nil {
			return 0, err
		}
	}
	remark := ""
	if posting.DiscountMinor > 0 {
		remark = "优惠券抵扣 " + pfmDecimalAmount(posting.DiscountMinor)
	}
	var category int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM pfm.account_category
		WHERE LOWER(COALESCE(name,'')) IN ('credit_card','creditcard','credit_card_repayment','early_loan_repayment')
		   OR display_name IN ('信用卡','信用卡还款','信用卡提前还款')
		ORDER BY id LIMIT 1`).Scan(&category)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errPFMSyncUnmapped
	}
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO pfm.account_account
		(account_date,account_type_id,expenditure,is_cash,owner_id_id,description,remark,cash_account_id,credit_card_id,debt_id)
		VALUES(CONCAT(?,' 12:00:00'),?,?,1,?,?,?,?,?,?)`,
		posting.OccurredOn, category, pfmDecimalAmount(cashPaid), cash.Owner, derefString(posting.Note), remark,
		cash.ID, card.ID, bill)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	nextStatus := 1
	nextAmount := previous
	var prepayment sql.NullInt64
	if posting.AmountMinor < remaining {
		nextStatus = 0
		nextAmount = sql.NullString{String: pfmDecimalAmount(remaining - posting.AmountMinor), Valid: true}
		result, err := tx.ExecContext(ctx, `INSERT INTO pfm.account_creditcard_prepayment
			(debt_id,credit_card_id,cash_account_id,owner_id_id,gross_amount,coupon_amount,cash_amount,repayment_date)
			VALUES(?,?,?,?,?,?,?,CONCAT(?,' 12:00:00'))`,
			bill, card.ID, cash.ID, cash.Owner, pfmDecimalAmount(posting.AmountMinor), pfmDecimalAmount(posting.DiscountMinor), pfmDecimalAmount(cashPaid), posting.OccurredOn)
		if err != nil {
			return 0, err
		}
		prepayment.Int64, err = result.LastInsertId()
		if err != nil {
			return 0, err
		}
		prepayment.Valid = true
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pfm.account_debt SET status=?,debt_amount=? WHERE id=?`, nextStatus, nextAmount, bill); err != nil {
		return 0, err
	}
	// Capture the database's serialized representation after assignment.
	if err := tx.QueryRowContext(ctx, `SELECT CAST(debt_amount AS CHAR) FROM pfm.account_debt WHERE id=?`, bill).Scan(&nextAmount); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pfm_sync_repayments
		(household_id,pfm_row_id,debt_id,previous_amount,next_amount,next_status,prepayment_id)
		VALUES(?,?,?,?,?,?,?)`, household, id, bill, previous, nextAmount, nextStatus, prepayment)
	return id, err
}

func pfmBillChoices(ctx context.Context, tx *sql.Tx, card pfmAccountBinding, amount int64, dueOn string) error {
	rows, err := tx.QueryContext(ctx, `SELECT CAST(d.id AS CHAR),
		COALESCE(DATE_FORMAT(d.repayment_deadline,'%Y-%m-%d'),''),
		CAST(ROUND(COALESCE(NULLIF(GREATEST(d.debt_per_cycle,0),0),d.debt_amount,0)*100) AS SIGNED)
		FROM pfm.account_debt d JOIN pfm.account_debtcategory c ON c.id=d.debt_type_id
		WHERE d.owner_id_id=? AND d.credit_card_id=? AND d.status=0
          AND (NULLIF(?,'') IS NULL OR DATE(d.repayment_deadline)=?)
		  AND (LOWER(COALESCE(c.name,''))='credit_card' OR c.display_name='信用卡')
		  AND ROUND(COALESCE(NULLIF(GREATEST(d.debt_per_cycle,0),0),d.debt_amount,0)*100)>=?
		ORDER BY d.repayment_deadline, d.id LIMIT 50`, card.Owner, card.ID, dueOn, dueOn, amount)
	if err != nil {
		return err
	}
	defer rows.Close()
	required := &pfmBillRequired{Candidates: []pfmBillCandidate{}}
	for rows.Next() {
		var bill pfmBillCandidate
		if err := rows.Scan(&bill.ID, &bill.DueOn, &bill.Remaining); err != nil {
			return err
		}
		required.Candidates = append(required.Candidates, bill)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return required
}

// reversePFMCreditRepayment returns handled=false for a cash-to-cash transfer.
// It restores the previous statement only if no later PFM mutation depends on
// this payment. Native PFM repayments without a recorded preimage conflict.
func reversePFMCreditRepayment(ctx context.Context, tx *sql.Tx, household, previous string, remoteDeletionSequence int64) (bool, error) {
	var rowID, bill int64
	var amount, expectedAmount, actualAmount sql.NullString
	var expectedStatus, actualStatus int
	var prepayment sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT r.pfm_row_id,r.debt_id,r.previous_amount,r.next_amount,r.next_status,
			r.prepayment_id,CAST(d.debt_amount AS CHAR),d.status
		FROM pfm_sync_links l JOIN pfm_sync_repayments r
		  ON r.household_id=l.household_id AND r.pfm_row_id=l.pfm_row_id
		JOIN pfm.account_debt d ON d.id=r.debt_id
		WHERE l.household_id=? AND l.transaction_id=? FOR UPDATE`, household, previous).
		Scan(&rowID, &bill, &amount, &expectedAmount, &expectedStatus, &prepayment, &actualAmount, &actualStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return true, err
	}
	if expectedStatus != actualStatus || expectedAmount != actualAmount {
		return true, errPFMSyncConflict
	}
	var changed bool
	if err := tx.QueryRowContext(ctx, `SELECT
		(?=0 AND NOT EXISTS(SELECT 1 FROM pfm.account_account WHERE id=? AND debt_id=?))
		OR EXISTS(SELECT 1 FROM pfm.account_account WHERE debt_id=? AND id>?)
		OR EXISTS(SELECT 1 FROM pfm.tinynest_sync_outbox WHERE row_id=? AND sequence_no<>? AND delivered_at IS NULL)`,
		remoteDeletionSequence, rowID, bill, bill, rowID, rowID, remoteDeletionSequence).Scan(&changed); err != nil {
		return true, err
	}
	if changed {
		return true, errPFMSyncConflict
	}
	if prepayment.Valid {
		result, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_creditcard_prepayment
			WHERE id=? AND debt_id=? AND coupon_amount=0`, prepayment.Int64, bill)
		if err != nil {
			return true, err
		}
		if count, err := result.RowsAffected(); err != nil || count != 1 {
			return true, errPFMSyncConflict
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_accountlabel WHERE account_id_id=?`, rowID); err != nil {
		return true, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pfm.account_account WHERE id=?`, rowID); err != nil {
		return true, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE pfm.account_debt SET status=0,debt_amount=? WHERE id=?`, amount, bill)
	return true, err
}

func registerNativePFMRepayment(ctx context.Context, tx *sql.Tx, household string, posting pfmPosting) error {
	if posting.DebtBeforeStatus == nil || *posting.DebtBeforeStatus != 0 ||
		posting.DebtBeforeRemaining == nil || *posting.DebtBeforeRemaining < posting.ExpenseMinor {
		return nil
	}
	var after sql.NullString
	var afterMinor sql.NullInt64
	var status int
	var later bool
	if err := tx.QueryRowContext(ctx, `SELECT CAST(d.debt_amount AS CHAR),
		CAST(ROUND(d.debt_amount*100) AS SIGNED),d.status,
		EXISTS(SELECT 1 FROM pfm.account_account a WHERE a.debt_id=d.id AND a.id>?)
		FROM pfm.account_debt d WHERE d.id=? AND d.owner_id_id=? FOR UPDATE`,
		posting.RowID, posting.DebtID, posting.OwnerID).Scan(&after, &afterMinor, &status, &later); err != nil {
		return err
	}
	if later {
		return nil
	}
	remaining := *posting.DebtBeforeRemaining - posting.ExpenseMinor
	var prepayment sql.NullInt64
	switch {
	case remaining == 0 && status == 1:
		if (posting.DebtBeforeAmount != nil) != after.Valid ||
			(after.Valid && *posting.DebtBeforeAmount != after.String) {
			return nil
		}
	case remaining > 0 && status == 0 && afterMinor.Valid && afterMinor.Int64 == remaining:
		var count int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*),MIN(id) FROM pfm.account_creditcard_prepayment
			WHERE debt_id=? AND owner_id_id=? AND cash_account_id=? AND coupon_amount=0
			  AND CAST(ROUND(gross_amount*100) AS SIGNED)=? AND DATE(repayment_date)=?`,
			posting.DebtID, posting.OwnerID, posting.CashID, posting.ExpenseMinor, posting.OccurredOn).Scan(&count, &prepayment)
		if err != nil {
			return err
		}
		if count != 1 {
			return nil
		}
	default:
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO pfm_sync_repayments
		(household_id,pfm_row_id,debt_id,previous_amount,next_amount,next_status,prepayment_id)
		VALUES(?,?,?,?,?,?,?)`, household, posting.RowID, posting.DebtID, posting.DebtBeforeAmount, after, status, prepayment)
	return err
}
