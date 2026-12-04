package api

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func (a *API) lockRepaymentCard(ctx context.Context, tx *sql.Tx, householdID, accountID string) error {
	// Take the row lock before the first consistent read in MySQL.
	query := "SELECT id FROM accounts WHERE household_id=? AND id=? AND kind='credit'"
	if a.DB.IsMySQL() {
		query += " FOR UPDATE"
	}
	var id string
	return tx.QueryRowContext(ctx, query, householdID, accountID).Scan(&id)
}

func (a *API) validateRepaymentBill(ctx context.Context, tx *sql.Tx, householdID string, in transferInput) (string, error) {
	if !validDate(in.BillPeriodEnd) {
		return "", errors.New("请选择有效账单")
	}
	id := in.ToAccountID
	today := dateOnly(a.businessToday())
	on := today.Format(time.DateOnly)
	cards, _, err := loadCreditCards(ctx, tx, householdID)
	if err != nil {
		return "", err
	}
	card := cards[id]
	if card == nil || card.status != "active" {
		return "", errors.New("信用卡不存在")
	}
	if err := loadCreditEvents(ctx, tx, householdID, on, map[string]*creditCardState{id: card}); err != nil {
		return "", err
	}
	forecasts, err := loadStatementForecasts(ctx, tx, householdID, on)
	if err != nil {
		return "", err
	}
	if bill, ok := forecasts[id]; ok {
		useBankDeadline(card, bill)
		projected := forecastCreditCard(card, bill)
		card = &projected
	}
	buckets, _, _, _, _ := allocateCreditDebt(card, today)
	for _, bill := range payableCreditBills(buckets, today) {
		if bill.EndOn == in.BillPeriodEnd && int64(in.Amount) <= bill.AmountMinor {
			return bill.DueOn, nil
		}
	}
	return "", errors.New("账单已结清、已变更或还款金额超过剩余应还")
}
