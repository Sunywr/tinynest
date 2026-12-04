package api

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func (a *API) cashScheduledDues(ctx context.Context, householdID string, today, horizon time.Time) ([]cashDue, error) {
	mortgages, err := a.cashMortgageDues(ctx, householdID, today.Format(time.DateOnly), horizon.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	insurance, err := a.cashInsuranceDues(ctx, householdID, today, horizon)
	return append(mortgages, insurance...), err
}

func (a *API) cashMortgageDues(ctx context.Context, householdID, today, horizon string) ([]cashDue, error) {
	paidRows, err := a.DB.QueryContext(ctx, `
		SELECT t.occurred_on, SUM(t.amount_minor)
		FROM transactions t
		JOIN accounts a ON a.id=t.account_id AND a.household_id=t.household_id AND a.kind='cash'
		LEFT JOIN categories c ON c.id=t.category_id AND c.household_id=t.household_id
		WHERE t.household_id=? AND t.type='expense' AND t.status='posted'
		  AND t.occurred_on BETWEEN ? AND ?
		  AND (c.name='房贷' OR t.note LIKE '%房贷月供%')
		GROUP BY t.occurred_on`, householdID, today, horizon)
	if err != nil {
		return nil, err
	}
	paid := map[string]int64{}
	for paidRows.Next() {
		var on string
		var amount int64
		if err := paidRows.Scan(&on, &amount); err != nil {
			paidRows.Close()
			return nil, err
		}
		paid[on] = amount
	}
	err = paidRows.Err()
	paidRows.Close()
	if err != nil {
		return nil, err
	}

	rows, err := a.DB.QueryContext(ctx, `SELECT payload FROM properties WHERE household_id=? ORDER BY id`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dues []cashDue
	for rows.Next() {
		var input propertyInput
		var payload []byte
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &input); err != nil {
			return nil, err
		}
		for _, installment := range propertyPlan(propertyRecord{propertyInput: input}) {
			if installment.On < today || installment.On > horizon || installment.Cash <= 0 {
				continue
			}
			offset := min(paid[installment.On], installment.Cash)
			paid[installment.On] -= offset
			if cash := installment.Cash - offset; cash > 0 {
				dues = append(dues, cashDue{Kind: "mortgage", Name: input.Name + " · 房贷",
					On: installment.On, AmountMinor: cash})
			}
		}
	}
	return dues, rows.Err()
}

var insuranceInstallment = regexp.MustCompile(`^(.+?)\s*·\s*([0-9]+)/([0-9]+)\s*$`)

type insurancePosting struct {
	on           time.Time
	index, count int
	amount       int64
}

func (a *API) cashInsuranceDues(ctx context.Context, householdID string, today, horizon time.Time) ([]cashDue, error) {
	rows, err := a.DB.QueryContext(ctx, `
		SELECT a.id, COALESCE(a.owner_member_id,t.member_id,''), t.note, t.occurred_on, t.amount_minor
		FROM transactions t
		JOIN accounts a ON a.id=t.account_id AND a.household_id=t.household_id AND a.kind='cash'
		JOIN categories c ON c.id=t.category_id AND c.household_id=t.household_id AND c.name='保险'
		WHERE t.household_id=? AND t.type='expense' AND t.status='posted' AND t.note IS NOT NULL
		  AND t.occurred_on>=? AND t.occurred_on<=?
		ORDER BY t.occurred_on DESC,t.id DESC`, householdID, today.AddDate(-3, 0, 0).Format(time.DateOnly), horizon.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type policyKey struct {
		account, owner, name string
		count                int
	}
	policies := map[policyKey][]insurancePosting{}
	for rows.Next() {
		var key policyKey
		var note, on string
		var item insurancePosting
		if err := rows.Scan(&key.account, &key.owner, &note, &on, &item.amount); err != nil {
			return nil, err
		}
		match := insuranceInstallment.FindStringSubmatch(note)
		if match == nil || strings.Contains(match[1], "招商信诺") {
			continue
		}
		key.name = strings.TrimSpace(match[1])
		item.index, _ = strconv.Atoi(match[2])
		item.count, _ = strconv.Atoi(match[3])
		if item.index < 1 || item.index > item.count {
			continue
		}
		key.count = item.count
		item.on, err = time.Parse(time.DateOnly, on)
		if err != nil {
			return nil, err
		}
		policies[key] = append(policies[key], item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var dues []cashDue
	for key, history := range policies {
		dues = append(dues, forecastInsurance(key.name, key.owner, history, today, horizon)...)
	}
	return dues, nil
}

func forecastInsurance(name, owner string, history []insurancePosting, today, horizon time.Time) []cashDue {
	booked := map[int]bool{}
	var known []insurancePosting
	for _, item := range history {
		booked[item.index] = true
		if !item.on.After(today) && len(known) < 2 {
			known = append(known, item)
		}
	}
	if len(known) != 2 || known[0].index != known[1].index+1 {
		return nil
	}
	latest, previous := known[0], known[1]
	cadence := (latest.on.Year()-previous.on.Year())*12 + int(latest.on.Month()-previous.on.Month())
	if cadence != 1 && cadence != 12 {
		return nil
	}
	day := max(latest.on.Day(), previous.on.Day())
	if latest.on.Day() == clampDay(latest.on.Year(), latest.on.Month(), 31).Day() &&
		previous.on.Day() == clampDay(previous.on.Year(), previous.on.Month(), 31).Day() {
		day = 31
	}
	// Stop projecting a policy when its next premium is already overdue and
	// missing from the ledger. A historical pattern alone cannot confirm it.
	if clampDay(latest.on.Year(), latest.on.Month()+time.Month(cadence), day).Before(today) {
		return nil
	}
	var dues []cashDue
	for i := 1; i <= latest.count-latest.index; i++ {
		due := clampDay(latest.on.Year(), latest.on.Month()+time.Month(i*cadence), day)
		if due.After(horizon) {
			break
		}
		if !booked[latest.index+i] {
			dues = append(dues, cashDue{Kind: "insurance", OwnerMemberID: owner, Name: name,
				On: due.Format(time.DateOnly), AmountMinor: latest.amount})
		}
	}
	return dues
}
