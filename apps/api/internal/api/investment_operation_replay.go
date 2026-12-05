package api

import (
	"context"
	"database/sql"
	"math/big"
)

type investmentReplayRow struct {
	input                                 investmentOperationInput
	terms                                 operationTerms
	quantity, openingQuantity, cash, cost int64
	gross, breakEven, valuationPrice      sql.NullInt64
}

func (a *API) replaceInvestmentOperation(ctx context.Context, tx *sql.Tx, p Principal, in investmentOperationInput, kind string) error {
	var firstSequence int64
	var symbol, name string
	var currentPrice int64
	if err := tx.QueryRowContext(ctx, `SELECT o.sequence_no,h.symbol,h.name,h.price_micros
		FROM investment_operations o JOIN investment_holdings h
		ON h.household_id=o.household_id AND h.id=o.holding_id
		WHERE o.household_id=? AND o.id=? AND o.account_id=? AND o.holding_id=?`,
		p.HouseholdID, in.ReplacesID, in.AccountID, in.HoldingID).Scan(&firstSequence, &symbol, &name, &currentPrice); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT o.id,o.action,o.occurred_on,o.quantity_micros,o.cash_minor,
		o.gross_amount_minor,o.net_cost_minor,o.break_even_micros,o.valuation_price_micros,o.trade_fee_rate_ppm,o.entry_id,o.fee_entry_id,o.fee_transaction_id,
		COALESCE(o.opening_quantity_micros,(SELECT prior.quantity_micros FROM investment_operations prior
			WHERE prior.household_id=o.household_id AND prior.holding_id=o.holding_id AND prior.sequence_no<o.sequence_no
			ORDER BY prior.sequence_no DESC LIMIT 1),0),
		COALESCE(o.dividend_reminder_id,(SELECT d.id FROM investment_dividend_reminders d
			WHERE d.household_id=o.household_id AND d.id=o.id AND d.resolution='confirmed'),''),
		COALESCE((SELECT a.id FROM journal_lines l JOIN accounts a
			ON a.household_id=o.household_id AND a.ledger_code=l.account_code AND a.kind='cash'
			WHERE l.entry_id=o.entry_id LIMIT 1),'')
		FROM investment_operations o
		WHERE o.household_id=? AND o.account_id=? AND o.holding_id=? AND o.sequence_no>=?
		ORDER BY o.sequence_no`, p.HouseholdID, in.AccountID, in.HoldingID, firstSequence)
	if err != nil {
		return err
	}
	defer rows.Close()
	var operations []investmentReplayRow
	for rows.Next() {
		var row investmentReplayRow
		row.input.AccountID, row.input.HoldingID = in.AccountID, in.HoldingID
		row.terms.preserveRate = true
		row.terms.settlement = &operationSettlement{}
		if err := rows.Scan(&row.input.ID, &row.input.Action, &row.input.On, &row.quantity, &row.cash,
			&row.gross, &row.cost, &row.breakEven, &row.valuationPrice, &row.terms.feeRate, &row.terms.settlement.entryID, &row.terms.settlement.feeEntryID, &row.terms.settlement.feeTransactionID, &row.openingQuantity,
			&row.terms.reminderID, &row.input.CashAccountID); err != nil {
			return err
		}
		row.terms.settlement.legacyGross = !row.gross.Valid
		operations = append(operations, row)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(operations) == 0 || operations[0].input.ID != in.ReplacesID ||
		operations[0].input.Action != in.Action || in.DividendReminder {
		return errInvestmentOperation
	}
	for i := len(operations) - 1; i >= 0; i-- {
		if err := a.undoInvestmentOperation(ctx, tx, p, operations[i].input.ID, true, i != 0); err != nil {
			return err
		}
	}
	operations[0].input = in
	operations[0].terms.settlement = nil
	recalibrated := false
	for i, row := range operations {
		change := row.input
		if i != 0 {
			row.restoreInput(&change)
		}
		if change.Action == "reconcile" {
			recalibrated = true
		}
		if change.Action == "open" {
			change.Symbol, change.Name, change.HoldingID = symbol, name, ""
			change.ValuationPrice = row.valuationPrice.Int64
		}
		if err := a.applyInvestmentOperation(ctx, tx, p, change, kind, row.terms); err != nil {
			return err
		}
	}
	if len(operations) < 2 || recalibrated {
		return nil
	}
	// Keep the current quote when rebuilding the history of an existing position.
	var quantity, cost, dividends int64
	if err := tx.QueryRowContext(ctx, `SELECT quantity_micros,cost_minor,dividends_minor FROM investment_holdings WHERE household_id=? AND id=?`,
		p.HouseholdID, in.HoldingID).Scan(&quantity, &cost, &dividends); err != nil {
		return err
	}
	market := new(big.Int).Mul(big.NewInt(currentPrice), big.NewInt(quantity))
	market.Quo(market, big.NewInt(10_000_000_000))
	pnl := new(big.Int).Sub(market, big.NewInt(cost))
	pnl.Sub(pnl, big.NewInt(dividends))
	if !market.IsInt64() || !pnl.IsInt64() {
		return errInvestmentOperation
	}
	_, err = tx.ExecContext(ctx, `UPDATE investment_holdings SET price_micros=?,market_value_minor=?,unrealized_pnl_minor=? WHERE household_id=? AND id=?`,
		currentPrice, market.Int64(), pnl.Int64(), p.HouseholdID, in.HoldingID)
	return err
}

// Restore the original instruction rather than treating a cumulative snapshot as
// a single trade. Later operations keep their original settlement and fee.
func (row *investmentReplayRow) restoreInput(change *investmentOperationInput) {
	change.Amount = row.gross.Int64
	if !row.gross.Valid {
		change.Amount = grossInvestmentAmount(change.Action, row.cash)
	}
	switch change.Action {
	case "open":
		change.Quantity = row.quantity
	case "buy":
		change.Quantity = row.quantity - row.openingQuantity
	case "sell":
		change.Quantity = row.openingQuantity - row.quantity
	case "reconcile":
		change.Quantity, change.Amount, change.ValuationPrice = row.quantity, row.cost, row.valuationPrice.Int64
	case "break_even":
		change.BreakEven = row.breakEven.Int64
		if !row.breakEven.Valid {
			row.terms.legacyQuantity, row.terms.legacyCost = row.quantity, row.cost
		}
	}
	switch change.Action {
	case "open", "buy":
		actual := -row.cash - change.Amount
		row.terms.actualFee = &actual
	case "sell", "close":
		actual := change.Amount - row.cash
		row.terms.actualFee = &actual
	}
}
