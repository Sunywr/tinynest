package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"tinynest/api/internal/db"
	"tinynest/api/internal/money"
)

type propertyLoan struct {
	ImportedPlan []propertyInstallment `json:"imported_plan,omitempty"`
	Name         string                `json:"name"`
	Principal    int64                 `json:"principal_minor"`
	Rate         int64                 `json:"rate_bp"`
	Months       int                   `json:"months"`
	FirstDue     string                `json:"first_due"`
	Method       string                `json:"method"`
	Prepayments  []propertyPrepayment  `json:"prepayments"`
}

type propertyPrepayment struct {
	On                 string `json:"on"`
	Amount             int64  `json:"amount_minor"`
	Strategy           string `json:"strategy"`
	MonthlyPayment     int64  `json:"monthly_payment_minor,omitempty"`
	RemainingPrincipal *int64 `json:"remaining_principal_minor,omitempty"`
}

type propertyFund struct {
	Name       string `json:"name"`
	Balance    int64  `json:"balance_minor"`
	Monthly    int64  `json:"monthly_minor"`
	DepositDay int    `json:"deposit_day"`
}

type propertyInput struct {
	Address  string         `json:"address,omitempty"`
	Name     string         `json:"name"`
	FundAsOf string         `json:"fund_as_of"`
	Funds    []propertyFund `json:"funds"`
	Loans    []propertyLoan `json:"loans"`
}

type propertyRecord struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
	propertyInput
}

type propertyInstallment struct {
	On           string `json:"on"`
	Loan         int    `json:"loan"`
	Principal    int64  `json:"principal_minor"`
	Interest     int64  `json:"interest_minor"`
	Remaining    int64  `json:"remaining_minor"`
	Fund         int64  `json:"fund_minor"`
	Cash         int64  `json:"cash_minor"`
	FundOpening  int64  `json:"fund_opening_minor"`
	FundDeposits int64  `json:"fund_deposits_minor"`
	FundClosing  int64  `json:"fund_closing_minor"`
}

const propertyAmountLimit = 100_000_000_000

func propertyDate(on string) time.Time {
	date, _ := time.Parse(time.DateOnly, on)
	return date
}

func propertyMonthDay(anchor time.Time, months, day int) time.Time {
	first := time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, months, 0)
	return first.AddDate(0, 0, min(day, first.AddDate(0, 1, -1).Day())-1)
}

func propertyPayment(principal, rate int64, months int) int64 {
	// Find the smallest integer-cent monthly payment that retires the loan.
	low, high := int64(1), principal+propertyInterest(principal, rate)
	for low < high {
		payment := (low + high) / 2
		balance := principal
		for i := 0; i < months && balance > 0; i++ {
			interest := propertyInterest(balance, rate)
			if payment <= interest {
				break
			}
			balance += interest - payment
		}
		if balance > 0 {
			low = payment + 1
		} else {
			high = payment
		}
	}
	return low
}

func propertyInterest(principal, rate int64) int64 {
	return (principal*rate + 60000) / 120000
}

func propertyLoanPlan(loan propertyLoan, index int) ([]propertyInstallment, int64, bool) {
	rows := []propertyInstallment{}
	balance := loan.Principal
	anchor := propertyDate(loan.FirstDue)
	payment := propertyPayment(balance, loan.Rate, loan.Months)
	perPrincipal := (balance + int64(loan.Months) - 1) / int64(loan.Months)
	var totalInterest int64
	event := 0
	horizon := loan.Months
	fixedPayment := loan.Method != "equal_principal"
	for month := 0; month < horizon && balance > 0; month++ {
		due := propertyMonthDay(anchor, month, anchor.Day()).Format(time.DateOnly)
		if month < len(loan.ImportedPlan) {
			baseline := loan.ImportedPlan[month]
			due = baseline.On
			if event == 0 {
				if len(loan.Prepayments) == 0 || loan.Prepayments[0].On > due {
					baseline.Loan = index
					rows = append(rows, baseline)
					balance = baseline.Remaining
					totalInterest += baseline.Interest
					continue
				}
				// Preserve the scheduled payment on the first affected date.
				payment = baseline.Principal + baseline.Interest
				perPrincipal = baseline.Principal
			}
		}
		for event < len(loan.Prepayments) && loan.Prepayments[event].On <= due {
			prepay := loan.Prepayments[event]
			if prepay.Strategy == "calibrate" && prepay.RemainingPrincipal != nil {
				balance = *prepay.RemainingPrincipal
			} else if prepay.Amount > balance {
				return nil, 0, false
			} else {
				balance -= prepay.Amount
			}
			if prepay.Strategy == "custom_payment" || prepay.Strategy == "calibrate" {
				payment = prepay.MonthlyPayment
				fixedPayment = true
				horizon = month + 480
			} else if balance > 0 && prepay.Strategy == "reduce_payment" {
				fixedPayment = loan.Method != "equal_principal"
				remaining := horizon - month
				payment = propertyPayment(balance, loan.Rate, remaining)
				perPrincipal = (balance + int64(remaining) - 1) / int64(remaining)
			} else if balance > 0 {
				projected := balance
				limit := max(horizon, 480)
				horizon = month
				for projected > 0 && horizon < limit {
					principal := payment - propertyInterest(projected, loan.Rate)
					if !fixedPayment {
						principal = perPrincipal
					}
					if principal <= 0 {
						return nil, 0, false
					}
					projected -= principal
					horizon++
				}
			}
			event++
		}
		if balance == 0 {
			break
		}
		interest := propertyInterest(balance, loan.Rate)
		principal := min(balance, payment-interest)
		if !fixedPayment {
			principal = min(balance, perPrincipal)
		}
		if principal <= 0 {
			return nil, 0, false
		}
		balance -= principal
		totalInterest += interest
		rows = append(rows, propertyInstallment{On: due, Loan: index, Principal: principal, Interest: interest, Remaining: balance})
	}
	return rows, totalInterest, event == len(loan.Prepayments) && balance == 0
}

func propertyPlan(record propertyRecord) []propertyInstallment {
	rows := []propertyInstallment{}
	for index, loan := range record.Loans {
		plan, _, _ := propertyLoanPlan(loan, index)
		rows = append(rows, plan...)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].On < rows[j].On })
	funds := append([]propertyFund(nil), record.Funds...)
	asOf := propertyDate(record.FundAsOf)
	next := make([]time.Time, len(funds))
	for i, fund := range funds {
		next[i] = propertyMonthDay(asOf, 0, fund.DepositDay)
		if !next[i].After(asOf) {
			next[i] = propertyMonthDay(asOf, 1, fund.DepositDay)
		}
	}
	for i := range rows {
		row := &rows[i]
		row.Cash = row.Principal + row.Interest
		due := propertyDate(row.On)
		if due.Before(asOf) {
			continue
		}
		for j := range funds {
			fund := &funds[j]
			row.FundOpening += fund.Balance
			for !next[j].After(due) {
				fund.Balance += fund.Monthly
				row.FundDeposits += fund.Monthly
				next[j] = propertyMonthDay(next[j], 1, fund.DepositDay)
			}
			offset := min(fund.Balance, row.Cash)
			fund.Balance -= offset
			row.FundClosing += fund.Balance
			row.Fund += offset
			row.Cash -= offset
		}
	}
	return rows
}

type propertyLoanSummary struct {
	Name        string `json:"name"`
	Principal   int64  `json:"principal_minor"`
	NextDue     string `json:"next_due,omitempty"`
	NextPayment int64  `json:"next_payment_minor"`
}

type propertySummary struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Address         string                `json:"address,omitempty"`
	LoanCount       int                   `json:"loan_count"`
	Loans           []propertyLoanSummary `json:"loans"`
	Principal       int64                 `json:"principal_minor"`
	FundBalance     int64                 `json:"fund_balance_minor"`
	NextDue         string                `json:"next_due,omitempty"`
	NextPayment     int64                 `json:"next_payment_minor"`
	FirstCashDue    string                `json:"first_cash_due,omitempty"`
	FirstCashAmount int64                 `json:"first_cash_minor"`
}

func summarizeProperty(item propertyRecord, today string) propertySummary {
	summary := propertySummary{ID: item.ID, Name: item.Name, Address: item.Address, LoanCount: len(item.Loans)}
	for _, fund := range item.Funds {
		summary.FundBalance += fund.Balance
	}
	summary.Loans = make([]propertyLoanSummary, len(item.Loans))
	for index, loan := range item.Loans {
		summary.Loans[index].Name = loan.Name
	}
	for _, row := range propertyPlan(item) {
		if row.On < today {
			continue
		}
		loan := &summary.Loans[row.Loan]
		if loan.NextDue == "" {
			loan.NextDue = row.On
			loan.NextPayment = row.Principal + row.Interest
			loan.Principal = row.Principal + row.Remaining
			summary.Principal += loan.Principal
		}
		if row.Cash > 0 && summary.FirstCashDue == "" {
			summary.FirstCashDue = row.On
		}
		if row.On == summary.FirstCashDue {
			summary.FirstCashAmount += row.Cash
		}
		if summary.NextDue == "" {
			summary.NextDue = row.On
		}
		if row.On == summary.NextDue {
			summary.NextPayment += row.Principal + row.Interest
		}
	}
	return summary
}

func propertyView(item propertyRecord, interestSaved *int64) map[string]any {
	plan := propertyPlan(item)
	// The calculation uses the imported schedule, and the client needs only the resulting rows.
	item.Loans = append([]propertyLoan{}, item.Loans...)
	for i := range item.Loans {
		item.Loans[i].ImportedPlan = nil
	}
	view := map[string]any{"property": item, "plan": plan}
	if interestSaved != nil {
		view["interest_saved_minor"] = *interestSaved
	}
	return view
}

func (a *API) handleProperties(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, revision, payload FROM properties WHERE household_id=? ORDER BY id`, p.HouseholdID)
	if err != nil {
		internalErr(w, err)
		return
	}
	defer rows.Close()
	items := []propertySummary{}
	today := a.businessDate()
	for rows.Next() {
		var item propertyRecord
		var payload []byte
		if err = rows.Scan(&item.ID, &item.Revision, &payload); err == nil {
			err = json.Unmarshal(payload, &item.propertyInput)
		}
		if err != nil {
			internalErr(w, err)
			return
		}
		items = append(items, summarizeProperty(item, today))
	}
	if err = rows.Err(); err != nil {
		internalErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "today": today})
}

func (a *API) handleCreateProperty(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in propertyInput
	if decode(r, &in) != nil {
		writeErr(w, 400, "invalid_request", "房产配置无效")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validAccountName(in.Name) || in.FundAsOf < "1900-01-01" || len(in.Loans) > 8 || len(in.Funds) > 8 || !validDate(in.FundAsOf) || in.FundAsOf > a.businessDate() {
		writeErr(w, 400, "invalid_request", "请检查房产名称、公积金余额日期和账户数量")
		return
	}
	for _, loan := range in.Loans {
		if !validAccountName(loan.Name) || loan.Principal < 1 || loan.Principal > propertyAmountLimit || loan.Rate < 0 || loan.Rate > 3000 ||
			loan.Months < 1 || loan.Months > 480 || !validDate(loan.FirstDue) || loan.FirstDue > "2100-01-01" || loan.FirstDue < in.FundAsOf || (len(loan.Prepayments) != 0 || len(loan.ImportedPlan) != 0) ||
			(loan.Method != "equal_payment" && loan.Method != "equal_principal") {
			writeErr(w, 400, "invalid_request", "请检查贷款本金、利率、期数和首期日期")
			return
		}
	}
	if !validPropertyFunds(in.Funds) {
		writeErr(w, 400, "invalid_request", "请检查公积金余额、缴存额和到账日")
		return
	}
	payload, err := json.Marshal(in)
	if err != nil {
		internalErr(w, err)
		return
	}
	id := newID("property")
	err = a.DB.WithTx(r.Context(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(r.Context(), `INSERT INTO properties(household_id,id,payload) VALUES(?,?,?)`, p.HouseholdID, id, string(payload)); err != nil {
			return err
		}
		return audit(r.Context(), tx, p, "create_property", "property", id, "{}")
	})
	if err != nil {
		internalErr(w, err)
		return
	}
	writeJSON(w, 201, propertyRecord{ID: id, Revision: 1, propertyInput: in})
}

func validPropertyFunds(funds []propertyFund) bool {
	if len(funds) > 8 {
		return false
	}
	for _, fund := range funds {
		if !validAccountName(fund.Name) || fund.Balance < 0 || fund.Balance > propertyAmountLimit ||
			fund.Monthly < 0 || fund.Monthly > propertyAmountLimit || fund.DepositDay < 1 || fund.DepositDay > 31 {
			return false
		}
	}
	return true
}

var errPropertyConflict = errors.New("property revision conflict")

func (a *API) saveProperty(r *http.Request, p Principal, item *propertyRecord, action string, post func(*sql.Tx) error) error {
	ctx := r.Context()
	payload, err := json.Marshal(item.propertyInput)
	if err != nil {
		return err
	}
	err = a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE properties SET payload=?, revision=revision+1
			WHERE household_id=? AND id=? AND revision=?`, string(payload), p.HouseholdID, item.ID, item.Revision)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errPropertyConflict
		}
		if post != nil {
			if err := post(tx); err != nil {
				return err
			}
		}
		return audit(ctx, tx, p, action, "property", item.ID, "{}")
	})
	if err == nil {
		item.Revision++
	}
	return err
}

var errPropertyPaymentAccount = errors.New("请选择有效的现金扣款账户和支出分类")

func (a *API) bookPropertyPrepayment(r *http.Request, tx *sql.Tx, p Principal, v transactionValues, transactionID string) error {
	ctx := r.Context()
	account, err := loadActiveAccount(ctx, tx, p.HouseholdID, *v.AccountID)
	if err != nil || account.Kind != "cash" {
		return errPropertyPaymentAccount
	}
	entryID := newID("je")
	entry, err := a.buildTransactionEntry(ctx, tx, p.HouseholdID, v, transactionID, entryID)
	if err != nil {
		return errPropertyPaymentAccount
	}
	if err := db.SaveEntry(ctx, tx, entry, p.HouseholdID, "", p.Username); err != nil {
		return err
	}
	if err := insertTransactionRow(ctx, tx, p.HouseholdID, v, transactionID, entryID, "", p.Username); err != nil {
		return err
	}
	if err := audit(ctx, tx, p, "create_transaction", "transaction", transactionID, "{}"); err != nil {
		return err
	}
	return enqueuePFMLedgerEvent(ctx, tx, p.HouseholdID, "create", transactionID, "")
}

func writePropertySaveError(w http.ResponseWriter, err error) {
	if errors.Is(err, errPropertyConflict) {
		writeErr(w, 409, "conflict", "房产计划已更新，请刷新后重试")
	} else if errors.Is(err, errPropertyPaymentAccount) {
		writeErr(w, 400, "invalid_request", err.Error())
	} else {
		internalErr(w, err)
	}
}

func (a *API) handleProperty(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	ctx := r.Context()
	item := propertyRecord{ID: r.PathValue("id")}
	var payload []byte
	err := a.DB.QueryRowContext(ctx, `SELECT revision,payload FROM properties WHERE household_id=? AND id=?`, p.HouseholdID, item.ID).Scan(&item.Revision, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, "not_found", "房产不存在")
		return
	}
	if err == nil {
		err = json.Unmarshal(payload, &item.propertyInput)
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, propertyView(item, nil))
		return
	}
	if r.Method == http.MethodPatch {
		var in struct {
			Revision int64          `json:"revision"`
			FundAsOf string         `json:"fund_as_of"`
			Funds    []propertyFund `json:"funds"`
		}
		if decode(r, &in) != nil || !validDate(in.FundAsOf) || in.FundAsOf < "1900-01-01" || in.FundAsOf > a.businessDate() || !validPropertyFunds(in.Funds) {
			writeErr(w, 400, "invalid_request", "请检查公积金账户及余额日期")
			return
		}
		if in.Revision != item.Revision {
			writePropertySaveError(w, errPropertyConflict)
			return
		}
		item.FundAsOf, item.Funds = in.FundAsOf, in.Funds
		if err := a.saveProperty(r, p, &item, "update_property_funds", nil); err != nil {
			writePropertySaveError(w, err)
			return
		}
		writeJSON(w, 200, propertyView(item, nil))
		return
	}

	var in struct {
		propertyPrepayment
		Loan       int    `json:"loan"`
		Revision   int64  `json:"revision"`
		Commit     bool   `json:"commit"`
		AccountID  string `json:"account_id"`
		CategoryID string `json:"category_id"`
	}
	if decode(r, &in) != nil || in.Loan < 0 || in.Loan >= len(item.Loans) || !validDate(in.On) ||
		in.On < "1900-01-01" || (in.Commit && in.On > a.businessDate()) ||
		(in.Strategy != "reduce_term" && in.Strategy != "reduce_payment" && in.Strategy != "custom_payment" && in.Strategy != "calibrate") {
		writeErr(w, 400, "invalid_request", "请检查贷款、日期、金额和重算方式；实际还款不能晚于今天")
		return
	}
	calibration := in.Strategy == "calibrate"
	if calibration {
		if !in.Commit || in.Amount != 0 || in.RemainingPrincipal == nil || *in.RemainingPrincipal < 0 ||
			*in.RemainingPrincipal > propertyAmountLimit || in.MonthlyPayment < 0 || in.MonthlyPayment > propertyAmountLimit ||
			(*in.RemainingPrincipal > 0 && in.MonthlyPayment == 0) {
			writeErr(w, 400, "invalid_request", "请检查生效日期、剩余本金和月供")
			return
		}
	} else {
		custom := in.Strategy == "custom_payment"
		if in.Amount <= 0 || in.RemainingPrincipal != nil || in.MonthlyPayment > propertyAmountLimit ||
			(custom && in.MonthlyPayment <= 0) || (!custom && in.MonthlyPayment != 0) {
			writeErr(w, 400, "invalid_request", "请检查提前还款金额和自定义月供")
			return
		}
		if in.Commit && (in.AccountID == "" || in.CategoryID == "") {
			writePropertySaveError(w, errPropertyPaymentAccount)
			return
		}
	}
	if in.Revision != item.Revision {
		writeErr(w, 409, "conflict", "房产计划已更新，请刷新后重试")
		return
	}
	loan := &item.Loans[in.Loan]
	if n := len(loan.Prepayments); n > 0 && (in.On < loan.Prepayments[n-1].On || (!calibration && in.On == loan.Prepayments[n-1].On)) {
		writeErr(w, 400, "invalid_request", "生效日期不能早于贷款最近一次调整，实际提前还款须晚于该日期")
		return
	}
	_, before, _ := propertyLoanPlan(*loan, in.Loan)
	loan.Prepayments = append(loan.Prepayments, in.propertyPrepayment)
	_, after, ok := propertyLoanPlan(*loan, in.Loan)
	if !ok {
		message := "提前还款金额超过剩余本金或日期晚于结清"
		if calibration {
			message = "生效日期须在结清前，月供须覆盖利息并能在480个月内还清"
		} else if in.Strategy == "custom_payment" {
			message = "请检查提前还款金额和日期，自定义月供须覆盖利息并能在480个月内还清"
		}
		writeErr(w, 400, "invalid_request", message)
		return
	}
	if calibration {
		if err := a.saveProperty(r, p, &item, "calibrate_property_loan", nil); err != nil {
			writePropertySaveError(w, err)
			return
		}
		writeJSON(w, 200, propertyView(item, nil))
		return
	}
	savedInterest := before - after
	if !in.Commit {
		writeJSON(w, 200, propertyView(item, &savedInterest))
		return
	}
	transactionID := newID("tx")
	note := "提前还贷 · " + item.Name + " · " + loan.Name
	values := transactionValues{
		Type: "expense", Amount: money.Minor(in.Amount), OccurredOn: in.On,
		AccountID: &in.AccountID, CategoryID: &in.CategoryID, Note: &note,
	}
	if err := a.saveProperty(r, p, &item, "record_property_prepayment", func(tx *sql.Tx) error {
		return a.bookPropertyPrepayment(r, tx, p, values, transactionID)
	}); err != nil {
		writePropertySaveError(w, err)
		return
	}
	view := propertyView(item, &savedInterest)
	view["transaction_id"] = transactionID
	writeJSON(w, 200, view)
}
