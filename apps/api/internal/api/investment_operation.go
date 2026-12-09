package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"unicode/utf8"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
	"tinynest/api/internal/money"
)

type investmentOperationInput struct {
	ReplacesID       string `json:"replaces_id"`
	DividendReminder bool   `json:"dividend_reminder"`
	ID               string `json:"id"`
	AccountID        string `json:"account_id"`
	HoldingID        string `json:"holding_id"`
	CashAccountID    string `json:"cash_account_id"`
	Symbol           string `json:"symbol"`
	Name             string `json:"name"`
	Action           string `json:"action"`
	On               string `json:"occurred_on"`
	Quantity         int64  `json:"quantity_micros"`
	Amount           int64  `json:"amount_minor"`
	ValuationPrice   int64  `json:"valuation_price_micros"`
	TradeFeeRate     *int64 `json:"trade_fee_rate_ppm"`
	ActualFee        *int64 `json:"actual_fee_minor"`
	BreakEven        int64  `json:"break_even_micros"`
}

var errInvestmentOperation = errors.New("持仓操作无效，请检查份额、金额、账户和投资代码")
var errInvestmentSellQuantity = errors.New("减仓份额不能超过当前持有份额")
var errInvestmentConflict = errors.New("持仓已更新，请刷新后重试")

func (a *API) handleInvestmentOperation(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Content-Type") == "application/octet-stream" {
		a.handleInvestmentReceipt(w, r)
		return
	}
	p, _ := principal(r)
	var in investmentOperationInput
	if decode(r, &in) != nil || in.ID == "" || len(in.ID) > 80 || !validDate(in.On) || in.On > a.businessDate() {
		writeErr(w, 400, "invalid_request", "请填写有效的操作日期")
		return
	}
	if in.TradeFeeRate != nil && (in.Action != "open" || in.ReplacesID != "" || *in.TradeFeeRate < 0 || *in.TradeFeeRate > tradeFeeRateScale) {
		writeErr(w, 400, "invalid_request", "建仓交易费率须在 0% 至 100% 之间")
		return
	}
	if in.ActualFee != nil && (in.Action != "sell" || in.ReplacesID != "" || *in.ActualFee < 0 || *in.ActualFee > in.Amount) {
		writeErr(w, 400, "invalid_request", "赎回手续费无效")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Symbol = strings.ToUpper(strings.TrimSpace(in.Symbol))
	ctx := r.Context()
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		var kind string
		// Serialize all operations against this account before reading its position.
		if _, err := tx.ExecContext(ctx, "UPDATE investment_accounts SET updated_at=updated_at WHERE household_id=? AND id=? AND status='active'", p.HouseholdID, in.AccountID); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, "SELECT kind FROM investment_accounts WHERE household_id=? AND id=? AND status='active'", p.HouseholdID, in.AccountID).Scan(&kind); err != nil {
			return err
		}
		if (in.TradeFeeRate != nil || (in.Action == "open" && in.ValuationPrice != 0)) && kind != "wealth" {
			return errInvestmentOperation
		}
		if in.ActualFee != nil && kind != "wealth" {
			return errInvestmentOperation
		}
		var replay string
		err := tx.QueryRowContext(ctx, "SELECT account_id FROM investment_operations WHERE household_id=? AND id=?", p.HouseholdID, in.ID).Scan(&replay)
		if err == nil {
			if replay != in.AccountID {
				return errInvestmentConflict
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if in.ReplacesID != "" {
			return a.replaceInvestmentOperation(ctx, tx, p, in, kind)
		}
		reminderID := ""
		if in.DividendReminder {
			reminderID = in.ID
		}
		return a.applyInvestmentOperation(ctx, tx, p, in, kind, operationTerms{reminderID: reminderID, actualFee: in.ActualFee})

	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "投资账户或持仓不存在")
	case errors.Is(err, errInvestmentConflict), errors.Is(err, errInvestmentOperationLatest),
		errors.Is(err, errInvestmentOperationLegacy), errors.Is(err, errInvestmentOperationFee), errors.Is(err, errInvestmentOperationReversed):
		writeErr(w, 409, "investment_conflict", err.Error())
	case errors.Is(err, errInvestmentOperation), errors.Is(err, errInvestmentSellQuantity):
		writeErr(w, 400, "invalid_request", err.Error())
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}

type operationTerms struct {
	feeRate                    *int64
	preserveRate               bool
	settlement                 *operationSettlement
	actualFee                  *int64
	reminderID                 string
	legacyQuantity, legacyCost int64
}

type operationSettlement struct {
	entryID, feeEntryID, feeTransactionID *string
	legacyGross                           bool
}

func (a *API) applyInvestmentOperation(ctx context.Context, tx *sql.Tx, p Principal, in investmentOperationInput, kind string, terms operationTerms) error {
	var err error
	if terms.reminderID != "" {
		if in.Action != "dividend" {
			return errInvestmentOperation
		}
		result, err := tx.ExecContext(ctx, `UPDATE investment_dividend_reminders SET resolution='confirmed'
				WHERE household_id=? AND id=? AND account_id=? AND holding_id=?
				AND resolution IS NULL AND record_on<=? AND payable_on<=?`,
			p.HouseholdID, terms.reminderID, in.AccountID, in.HoldingID, in.On, in.On)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errInvestmentConflict
		}
	}

	var position investmentPosition
	var price, dividends, importedCost int64
	var savedStatus string
	holdingID := in.HoldingID
	if in.Action == "open" {
		if in.Symbol == "" || in.Name == "" || utf8.RuneCountInString(in.Name) > 191 || utf8.RuneCountInString(in.Symbol) > 64 || holdingID != "" {
			return errInvestmentOperation
		}
		err = tx.QueryRowContext(ctx, "SELECT id,status FROM investment_holdings WHERE household_id=? AND account_id=? AND symbol=?", p.HouseholdID, in.AccountID, in.Symbol).Scan(&holdingID, &savedStatus)
		if err == nil && savedStatus != "closed" {
			return errInvestmentConflict
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if holdingID == "" {
			holdingID = newID("ih")
			if _, err := tx.ExecContext(ctx, "INSERT INTO investment_holdings(id,household_id,account_id,symbol,name) VALUES(?,?,?,?,?)", holdingID, p.HouseholdID, in.AccountID, in.Symbol, in.Name); err != nil {
				return err
			}
		}
	} else {
		err = tx.QueryRowContext(ctx, "SELECT quantity_micros,price_micros,cost_minor,dividends_minor FROM investment_holdings WHERE household_id=? AND account_id=? AND id=? AND (status='active' OR (status='closed' AND ?))", p.HouseholdID, in.AccountID, holdingID, terms.reminderID != "").Scan(&position.quantityMicros, &price, &importedCost, &dividends)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT net_cost_minor FROM investment_operations WHERE household_id=? AND holding_id=? ORDER BY sequence_no DESC LIMIT 1", p.HouseholdID, holdingID).Scan(&position.netCostMinor)
		if errors.Is(err, sql.ErrNoRows) {
			position.netCostMinor = importedCost - dividends
		} else if err != nil {
			return err
		}
	}
	feeRate := terms.feeRate
	if !terms.preserveRate {
		query := "SELECT trade_fee_rate_ppm FROM investment_holdings WHERE household_id=? AND id=?"
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, holdingID).Scan(&feeRate); err != nil {
			return err
		}
		if in.TradeFeeRate != nil {
			feeRate = in.TradeFeeRate
			if _, err := tx.ExecContext(ctx, "UPDATE investment_holdings SET trade_fee_rate_ppm=? WHERE household_id=? AND id=?", feeRate, p.HouseholdID, holdingID); err != nil {
				return err
			}
		}
	}
	openingQuantity := position.quantityMicros
	if in.Action == "sell" && in.Quantity > openingQuantity {
		return errInvestmentSellQuantity
	}
	var valuationPrice, openingPrice *int64
	if in.Action == "reconcile" {
		if kind != "wealth" || in.ValuationPrice <= 0 || in.CashAccountID != "" {
			return errInvestmentOperation
		}
		previousPrice := price
		openingPrice, valuationPrice = &previousPrice, &in.ValuationPrice
		price = in.ValuationPrice
	}
	next, cash, err := position.apply(investmentChange{in.Action, in.Quantity, in.Amount, in.BreakEven})
	if err != nil {
		return errInvestmentOperation
	}
	if in.Action == "break_even" && terms.legacyQuantity > 0 {
		// Old adjustments recorded only the resulting cost. Preserve that ratio exactly.
		cost := new(big.Int).Mul(big.NewInt(position.quantityMicros), big.NewInt(terms.legacyCost))
		cost.Quo(cost, big.NewInt(terms.legacyQuantity))
		if !cost.IsInt64() {
			return errInvestmentOperation
		}
		next.netCostMinor = cost.Int64()
	}
	if in.Action == "break_even" && !terms.preserveRate && next.netCostMinor == position.netCostMinor {
		return nil
	}
	grossCash := cash
	fee := investmentTradeFee(in.Action, in.Amount)
	if feeRate != nil {
		fee = 0
		if tradeInvestmentAction(in.Action) || in.Action == "close" {
			// Split the amount to avoid multiplying a full int64 by the rate.
			rate := *feeRate
			whole, remainder := in.Amount/tradeFeeRateScale, in.Amount%tradeFeeRateScale
			fee = whole*rate + (remainder*rate+tradeFeeRateScale/2)/tradeFeeRateScale
		}
	}
	if terms.actualFee != nil {
		fee = *terms.actualFee
	}
	if fee > 0 {
		netCash := new(big.Int).Sub(big.NewInt(cash), big.NewInt(fee))
		netCost := new(big.Int).Add(big.NewInt(next.netCostMinor), big.NewInt(fee))
		if !netCash.IsInt64() || !netCost.IsInt64() {
			return errInvestmentOperation
		}
		cash, next.netCostMinor = netCash.Int64(), netCost.Int64()
	}
	if in.Action == "open" && in.ValuationPrice != 0 {
		if in.ValuationPrice < 0 || kind != "wealth" {
			return errInvestmentOperation
		}
		price, valuationPrice = in.ValuationPrice, &in.ValuationPrice
	} else if in.Action == "open" {
		computed := new(big.Int).Mul(big.NewInt(in.Amount), big.NewInt(10_000_000_000))
		computed.Quo(computed, big.NewInt(in.Quantity))
		if !computed.IsInt64() {
			return errInvestmentOperation
		}
		price = computed.Int64()
	}
	market := new(big.Int).Mul(big.NewInt(next.quantityMicros), big.NewInt(price))
	if valuationPrice != nil {
		market.Add(market, big.NewInt(5_000_000_000))
	}
	market.Quo(market, big.NewInt(10_000_000_000))
	if in.Action == "dividend" || in.Action == "dividend_tax" {
		netDividends := new(big.Int).Add(big.NewInt(dividends), big.NewInt(cash))
		if !netDividends.IsInt64() {
			return errInvestmentOperation
		}
		dividends = netDividends.Int64()
		if _, err := tx.ExecContext(ctx, "UPDATE investment_accounts SET dividends_minor=dividends_minor+? WHERE household_id=? AND id=?", cash, p.HouseholdID, in.AccountID); err != nil {
			return err
		}
	}
	pnl := new(big.Int).Sub(market, big.NewInt(next.netCostMinor))
	pnl.Sub(pnl, big.NewInt(dividends))
	if !market.IsInt64() || !pnl.IsInt64() {
		return errInvestmentOperation
	}
	status := "active"
	if in.Action == "close" || (in.Action == "sell" && next.quantityMicros == 0) {
		status = "closed"
	}
	if _, err := tx.ExecContext(ctx, `UPDATE investment_holdings SET status=?,quantity_micros=?,price_micros=?,cost_minor=?,market_value_minor=?,unrealized_pnl_minor=?,dividends_minor=?,last_trade_on=? WHERE household_id=? AND id=?`,
		status, next.quantityMicros, price, next.netCostMinor, market.Int64(), pnl.Int64(), dividends, in.On, p.HouseholdID, holdingID); err != nil {
		return err
	}
	var entryID, feeEntryID, feeTransactionID, feeCashAccount *string
	feeCredit := ledger.Subj("1020", in.AccountID)
	if terms.settlement != nil {
		entryID, feeEntryID, feeTransactionID = terms.settlement.entryID, terms.settlement.feeEntryID, terms.settlement.feeTransactionID
	} else if in.CashAccountID != "" {
		if kind != "wealth" || grossCash == 0 {
			return errInvestmentOperation
		}
		account, err := loadActiveAccount(ctx, tx, p.HouseholdID, in.CashAccountID)
		if err != nil || account.Kind != "cash" {
			return errInvestmentOperation
		}
		id := newID("je")
		debit, credit := account.Code, ledger.Subj("1020", in.AccountID)
		if grossCash < 0 {
			debit, credit = credit, debit
		}
		entry, err := ledger.New(id, "investment_operation", in.ID, in.On,
			ledger.Line{Account: debit, Debit: money.Minor(in.Amount)}, ledger.Line{Account: credit, Credit: money.Minor(in.Amount)})
		if err != nil {
			return err
		}
		if err := db.SaveEntry(ctx, tx, entry, p.HouseholdID, "", p.Username); err != nil {
			return err
		}
		entryID = &id
		feeCashAccount, feeCredit = &account.ID, account.Code
	} else if kind == "security" && cash != 0 {
		if _, err := tx.ExecContext(ctx, "UPDATE investment_accounts SET cash_minor=cash_minor+? WHERE household_id=? AND id=?", cash, p.HouseholdID, in.AccountID); err != nil {
			return err
		}
	}
	if terms.settlement == nil && fee > 0 && (kind == "security" || feeCashAccount != nil) {
		entry, txID, err := recordInvestmentFee(ctx, tx, p, in, fee, feeCredit, feeCashAccount)
		if err != nil {
			return err
		}
		feeEntryID, feeTransactionID = &entry, &txID
	}
	var breakEven *int64
	if in.Action == "break_even" && terms.legacyQuantity == 0 {
		breakEven = &in.BreakEven
	}
	grossAmount := &in.Amount
	if terms.settlement != nil && terms.settlement.legacyGross {
		grossAmount = nil
	}
	var reminderID *string
	if terms.reminderID != "" {
		reminderID = &terms.reminderID
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO investment_operations(household_id,id,account_id,holding_id,action,occurred_on,cash_minor,quantity_micros,net_cost_minor,entry_id,fee_entry_id,fee_transaction_id,opening_investment_minor,opening_quantity_micros,trade_fee_rate_ppm,gross_amount_minor,break_even_micros,dividend_reminder_id,valuation_price_micros,opening_price_micros,sequence_no)
   SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,COALESCE(MAX(sequence_no),0)+1 FROM investment_operations WHERE household_id=? AND holding_id=?`,
		p.HouseholdID, in.ID, in.AccountID, holdingID, in.Action, in.On, cash, next.quantityMicros, next.netCostMinor, entryID,
		feeEntryID, feeTransactionID, importedCost, openingQuantity, feeRate, grossAmount, breakEven, reminderID, valuationPrice, openingPrice, p.HouseholdID, holdingID); err != nil {
		return err
	}
	payload := "{}"
	if valuationPrice != nil {
		payload = fmt.Sprintf(`{"quantity_micros":%d,"price_micros":%d,"net_cost_minor":%d,"market_value_minor":%d}`,
			next.quantityMicros, price, next.netCostMinor, market.Int64())
	}
	return audit(ctx, tx, p, "investment_"+in.Action, "investment_holding", holdingID, payload)
}

func investmentTradeFee(action string, amount int64) int64 {
	if amount <= 0 || (action != "open" && action != "buy" && action != "sell") {
		return 0
	}
	// Round 0.03% to the nearest cent, then apply the five-yuan minimum.
	return max(500, amount/10000*3+(amount%10000*3+5000)/10000)
}

const investmentFeeEntryType = "investment_fee"

func recordInvestmentFee(ctx context.Context, tx *sql.Tx, p Principal, in investmentOperationInput, fee int64, creditCode string, accountID *string) (string, string, error) {
	category, err := ensureExpenseCategory(ctx, tx, p.HouseholdID, "investment_fee", "投资交易手续费", "", "")
	if err != nil {
		return "", "", err
	}
	txID, entryID := newID("tx"), newID("je")
	amount := money.Minor(fee)
	entry, err := ledger.New(entryID, investmentFeeEntryType, txID, in.On,
		ledger.Line{Account: ledger.ExpenseSubject(category), Debit: amount},
		ledger.Line{Account: creditCode, Credit: amount})
	if err != nil {
		return "", "", err
	}
	if err := db.SaveEntry(ctx, tx, entry, p.HouseholdID, "", p.Username); err != nil {
		return "", "", err
	}
	note := "投资交易手续费"
	values := transactionValues{Type: "expense", Amount: amount, OccurredOn: in.On, CategoryID: &category, AccountID: accountID, Note: &note}
	if err := insertTransactionRow(ctx, tx, p.HouseholdID, values, txID, entryID, "", p.Username); err != nil {
		return "", "", err
	}
	if err := audit(ctx, tx, p, "create_transaction", "transaction", txID, "{}"); err != nil {
		return "", "", err
	}
	return entryID, txID, nil
}
