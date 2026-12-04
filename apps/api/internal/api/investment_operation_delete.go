package api

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"net/http"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
)

var (
	errInvestmentOperationNotFound = errors.New("投资记录不存在")
	errInvestmentOperationLatest   = errors.New("只能删除该持仓最新的一条记录")
	errInvestmentOperationLegacy   = errors.New("该记录缺少还原所需信息，无法安全删除")
	errInvestmentOperationFee      = errors.New("该记录关联的手续费流水无法唯一确定，暂不能删除")
	errInvestmentOperationReversed = errors.New("该记录的账务分录已冲正，无法再次删除")
)

type storedInvestmentOperation struct {
	id                string
	accountID         string
	holdingID         string
	action            string
	occurredOn        string
	kind              string
	cash              int64
	quantity          int64
	netCost           int64
	openingInvestment sql.NullInt64
	openingQuantity   sql.NullInt64
	openingPrice      sql.NullInt64
	entryID           sql.NullString
	feeEntryID        sql.NullString
	feeTransactionID  sql.NullString
	sequence          int64
	reminderID        string
	grossAmount       sql.NullInt64
}

func tradeInvestmentAction(action string) bool {
	return action == "open" || action == "buy" || action == "sell"
}

// handleDeleteInvestmentOperation removes the newest recorded operation of a
// holding and restores the position plus any linked ledger or fee rows. Older
// operations stay immutable: deleting them would invalidate every later row.
func (a *API) handleDeleteInvestmentOperation(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	ctx := r.Context()
	id := r.PathValue("id")
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		return a.undoInvestmentOperation(ctx, tx, p, id, false, false)
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", errInvestmentOperationNotFound.Error())
	case errors.Is(err, errInvestmentOperationLatest), errors.Is(err, errInvestmentOperationLegacy),
		errors.Is(err, errInvestmentOperationFee), errors.Is(err, errInvestmentOperationReversed):
		writeErr(w, 409, "investment_conflict", err.Error())
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]bool{"deleted": true})
	}
}

// undoInvestmentOperation also supports replacement within the caller's transaction.
func (a *API) undoInvestmentOperation(ctx context.Context, tx *sql.Tx, p Principal, id string, keepHolding, keepSettlement bool) error {
	// Acquire the account lock before reading the operation or taking a snapshot.
	_, err := tx.ExecContext(ctx, `UPDATE investment_accounts SET updated_at=updated_at
		WHERE household_id=? AND status='active' AND id=(
			SELECT account_id FROM investment_operations WHERE household_id=? AND id=?
		)`, p.HouseholdID, p.HouseholdID, id)
	if err != nil {
		return err
	}

	var op storedInvestmentOperation
	if err := tx.QueryRowContext(ctx, `SELECT o.id,o.account_id,o.holding_id,o.action,o.occurred_on,
			o.cash_minor,o.quantity_micros,o.net_cost_minor,o.opening_investment_minor,o.opening_quantity_micros,o.opening_price_micros,
			o.entry_id,o.fee_entry_id,o.fee_transaction_id,o.sequence_no,ia.kind,o.gross_amount_minor,COALESCE(o.dividend_reminder_id,o.id)
			FROM investment_operations o
			JOIN investment_accounts ia ON ia.id=o.account_id AND ia.household_id=o.household_id
			WHERE o.household_id=? AND o.id=? AND ia.status='active'`, p.HouseholdID, id).
		Scan(&op.id, &op.accountID, &op.holdingID, &op.action, &op.occurredOn, &op.cash, &op.quantity,
			&op.netCost, &op.openingInvestment, &op.openingQuantity, &op.openingPrice, &op.entryID, &op.feeEntryID,
			&op.feeTransactionID, &op.sequence, &op.kind, &op.grossAmount, &op.reminderID); err != nil {
		return err
	}

	var maxSequence int64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sequence_no),0) FROM investment_operations WHERE household_id=? AND holding_id=?`,
		p.HouseholdID, op.holdingID).Scan(&maxSequence); err != nil {
		return err
	}
	if op.sequence != maxSequence {
		return errInvestmentOperationLatest
	}

	var holdingPrice, holdingDividends int64
	if err := tx.QueryRowContext(ctx,
		`SELECT price_micros,dividends_minor FROM investment_holdings
			 WHERE household_id=? AND account_id=? AND id=?`,
		p.HouseholdID, op.accountID, op.holdingID).Scan(&holdingPrice, &holdingDividends); err != nil {
		return err
	}

	var prevAction, prevOn string
	var prevQuantity, prevNetCost int64
	hasPrev := true
	err = tx.QueryRowContext(ctx, `SELECT action,occurred_on,quantity_micros,net_cost_minor
			FROM investment_operations WHERE household_id=? AND holding_id=? AND sequence_no<?
			ORDER BY sequence_no DESC LIMIT 1`,
		p.HouseholdID, op.holdingID, op.sequence).Scan(&prevAction, &prevOn, &prevQuantity, &prevNetCost)
	if errors.Is(err, sql.ErrNoRows) {
		hasPrev = false
	} else if err != nil {
		return err
	}

	priorDividends := holdingDividends
	if op.action == "dividend" || op.action == "dividend_tax" {
		priorDividends -= op.cash
	}
	var priorNetCost, priorQuantity int64
	switch op.action {
	case "break_even", "reconcile":
		if hasPrev {
			priorNetCost = prevNetCost
		} else if op.openingInvestment.Valid {
			priorNetCost = op.openingInvestment.Int64 - priorDividends
		} else {
			return errInvestmentOperationLegacy
		}
	default:
		// Cash operations satisfy priorNet = net_cost + cash.
		priorNetCost = op.netCost + op.cash
	}
	switch {
	case hasPrev:
		priorQuantity = prevQuantity
	case op.action == "open":
		priorQuantity = 0
	case op.openingQuantity.Valid:
		priorQuantity = op.openingQuantity.Int64
	case op.action == "dividend" || op.action == "dividend_tax" || op.action == "break_even":
		priorQuantity = op.quantity
	default:
		return errInvestmentOperationLegacy
	}

	if !keepSettlement && op.kind == "security" && !op.entryID.Valid {
		if _, err := tx.ExecContext(ctx,
			`UPDATE investment_accounts SET cash_minor=cash_minor-? WHERE household_id=? AND id=?`,
			op.cash, p.HouseholdID, op.accountID); err != nil {
			return err
		}
	}
	if op.action == "dividend" || op.action == "dividend_tax" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE investment_accounts SET dividends_minor=dividends_minor-? WHERE household_id=? AND id=?`,
			op.cash, p.HouseholdID, op.accountID); err != nil {
			return err
		}
	}

	if !keepSettlement && op.entryID.Valid {
		if err := a.reverseInvestmentEntry(ctx, tx, p, op.entryID.String); err != nil {
			return err
		}
	}
	if !keepSettlement && op.feeEntryID.Valid {
		if err := a.reverseInvestmentEntry(ctx, tx, p, op.feeEntryID.String); err != nil {
			return err
		}
		if op.feeTransactionID.Valid {
			if err := a.markFeeTransactionReversed(ctx, tx, p, op.feeTransactionID.String); err != nil {
				return err
			}
		}
	} else if !keepSettlement && !op.grossAmount.Valid && tradeInvestmentAction(op.action) && (op.kind == "security" || op.entryID.Valid) {
		feeEntry, feeTransaction, err := a.legacyInvestmentFee(ctx, tx, p, op)
		if err != nil {
			return err
		}
		if feeEntry != "" {
			if err := a.reverseInvestmentEntry(ctx, tx, p, feeEntry); err != nil {
				return err
			}
			if feeTransaction != "" {
				if err := a.markFeeTransactionReversed(ctx, tx, p, feeTransaction); err != nil {
					return err
				}
			}
		}
	}

	if op.action == "open" && !hasPrev {
		var dependencies int64
		if err := tx.QueryRowContext(ctx, `SELECT
				(SELECT COUNT(*) FROM investment_history WHERE household_id=? AND dividend_holding_id=?) +
				(SELECT COUNT(*) FROM investment_annual_returns WHERE holding_id=?) +
				(SELECT COUNT(*) FROM investment_manual_yields WHERE household_id=? AND holding_id=?) +
				(SELECT COUNT(*) FROM investment_dividend_reminders WHERE household_id=? AND holding_id=?)`,
			p.HouseholdID, op.holdingID, op.holdingID, p.HouseholdID, op.holdingID,
			p.HouseholdID, op.holdingID).Scan(&dependencies); err != nil {
			return err
		}
		if keepHolding || dependencies > 0 {
			pnl := new(big.Int).Sub(big.NewInt(-priorNetCost), big.NewInt(priorDividends))
			if _, err := tx.ExecContext(ctx, `UPDATE investment_holdings SET
					status='closed',quantity_micros=0,cost_minor=?,market_value_minor=0,
					unrealized_pnl_minor=?,dividends_minor=?,last_trade_on=NULL
					WHERE household_id=? AND id=?`,
				priorNetCost, pnl.Int64(), priorDividends, p.HouseholdID, op.holdingID); err != nil {
				return err
			}
		} else {
			for _, statement := range []string{
				`DELETE FROM investment_annual_returns WHERE holding_id=?`,
				`DELETE FROM investment_manual_yields WHERE household_id=? AND holding_id=?`,
				`DELETE FROM investment_dividend_reminders WHERE household_id=? AND holding_id=?`,
			} {
				var args []any
				if statement == `DELETE FROM investment_annual_returns WHERE holding_id=?` {
					args = []any{op.holdingID}
				} else {
					args = []any{p.HouseholdID, op.holdingID}
				}
				if _, err := tx.ExecContext(ctx, statement, args...); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx,
				`DELETE FROM investment_holdings WHERE household_id=? AND id=?`,
				p.HouseholdID, op.holdingID); err != nil {
				return err
			}
		}
	} else {
		status := "active"
		if hasPrev && prevAction == "close" {
			status = "closed"
		}
		if op.openingPrice.Valid {
			holdingPrice = op.openingPrice.Int64
		}
		market := new(big.Int).Mul(big.NewInt(priorQuantity), big.NewInt(holdingPrice))
		market.Quo(market, big.NewInt(10_000_000_000))
		pnl := new(big.Int).Sub(market, big.NewInt(priorNetCost))
		pnl.Sub(pnl, big.NewInt(priorDividends))
		var lastTrade any
		storedCost := priorNetCost
		if hasPrev {
			lastTrade = prevOn
		} else {
			// With no local operation left, readers derive net cost from the
			// imported gross cost less the dividends already on the position.
			gross := new(big.Int).Add(big.NewInt(priorNetCost), big.NewInt(priorDividends))
			if !gross.IsInt64() {
				return errInvestmentOperationLegacy
			}
			storedCost = gross.Int64()
		}
		if _, err := tx.ExecContext(ctx, `UPDATE investment_holdings SET
				status=?,quantity_micros=?,price_micros=?,cost_minor=?,market_value_minor=?,unrealized_pnl_minor=?,
				dividends_minor=?,last_trade_on=? WHERE household_id=? AND id=?`,
			status, priorQuantity, holdingPrice, storedCost, market.Int64(), pnl.Int64(),
			priorDividends, lastTrade, p.HouseholdID, op.holdingID); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM investment_operations WHERE household_id=? AND id=?`, p.HouseholdID, op.id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE investment_dividend_reminders SET resolution=NULL WHERE household_id=? AND id=? AND resolution='confirmed'`,
		p.HouseholdID, op.reminderID); err != nil {
		return err
	}
	action := "investment_delete"
	if keepHolding {
		action = "investment_replace"
	}
	return audit(ctx, tx, p, action, "investment_holding", op.holdingID, "{}")
}

// reverseInvestmentEntry books the compensating entry for an investment-linked
// journal entry, keeping the original occurred_on so period statistics net out.
func (a *API) reverseInvestmentEntry(ctx context.Context, tx *sql.Tx, p Principal, entryID string) error {
	original, err := loadEntry(ctx, tx, p.HouseholdID, entryID)
	if err != nil {
		return errInvestmentOperationReversed
	}
	reversal, err := original.Reverse(newID("je"), original.OccurredOn)
	if err != nil {
		return errInvestmentOperationReversed
	}
	if err := db.SaveEntry(ctx, tx, reversal, p.HouseholdID, "", p.Username); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE journal_entries SET status='reversed' WHERE id=? AND household_id=?`,
		entryID, p.HouseholdID); err != nil {
		return err
	}
	return nil
}

func (a *API) markFeeTransactionReversed(ctx context.Context, tx *sql.Tx, p Principal, transactionID string) error {
	result, err := tx.ExecContext(ctx,
		`UPDATE transactions SET status='reversed' WHERE id=? AND household_id=? AND status='posted'`,
		transactionID, p.HouseholdID)
	if err != nil {
		return err
	}
	if affected, err := result.RowsAffected(); err != nil {
		return err
	} else if affected != 1 {
		return errInvestmentOperationReversed
	}
	return nil
}

// legacyInvestmentFee finds the fee row written before fee links were stored.
// Candidates must belong to the same investment account, share the operation
// date, and satisfy the exact fee formula for the implied trade amount.
func (a *API) legacyInvestmentFee(ctx context.Context, tx *sql.Tx, p Principal, op storedInvestmentOperation) (string, string, error) {
	accountCode := ledger.Subj("1020", op.accountID)
	if op.kind != "security" {
		entry, err := loadEntry(ctx, tx, p.HouseholdID, op.entryID.String)
		if err != nil {
			return "", "", errInvestmentOperationFee
		}
		accountCode = ""
		for _, line := range entry.Lines {
			if line.Account != ledger.Subj("1020", op.accountID) {
				accountCode = line.Account
			}
		}
		if accountCode == "" {
			return "", "", nil
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.id,t.id,l.credit_minor
		FROM journal_entries e
		JOIN journal_lines l ON l.entry_id=e.id AND l.account_code=?
		JOIN transactions t ON t.entry_id=e.id AND t.household_id=e.household_id AND t.status='posted'
		WHERE e.household_id=? AND e.biz_type=? AND e.occurred_on=? AND e.status='posted'`,
		accountCode, p.HouseholdID, investmentFeeEntryType, op.occurredOn)
	if err != nil {
		return "", "", err
	}
	defer rows.Close()
	var matchedEntry, matchedTransaction string
	for rows.Next() {
		var entryID, transactionID string
		var fee int64
		if err := rows.Scan(&entryID, &transactionID, &fee); err != nil {
			return "", "", err
		}
		var amount int64
		switch op.action {
		case "open", "buy":
			amount = -op.cash - fee
		case "sell":
			amount = op.cash + fee
		default:
			continue
		}
		if amount <= 0 || investmentTradeFee(op.action, amount) != fee {
			continue
		}
		if matchedEntry != "" {
			return "", "", errInvestmentOperationFee
		}
		matchedEntry, matchedTransaction = entryID, transactionID
	}
	if err := rows.Err(); err != nil {
		return "", "", err
	}
	return matchedEntry, matchedTransaction, nil
}
