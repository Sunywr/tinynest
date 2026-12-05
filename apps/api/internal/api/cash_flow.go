package api

import (
	"context"
	"database/sql"
	"time"
)

type cashHistoryPoint struct {
	AccountID   string `json:"account_id"`
	On          string `json:"on"`
	ChangeMinor int64  `json:"change_minor"`
}

type cashDue struct {
	Kind          string `json:"kind,omitempty"`
	OwnerMemberID string `json:"owner_member_id"`
	Unbilled      bool   `json:"unbilled"`
	Name          string `json:"name"`
	On            string `json:"on"`
	AmountMinor   int64  `json:"amount_minor"`
}

type cashFlowTrend struct {
	StartOn string             `json:"start_on"`
	EndOn   string             `json:"end_on"`
	Paydays []string           `json:"paydays"`
	History []cashHistoryPoint `json:"history"`
	Dues    []cashDue          `json:"dues"`
}

func (a *API) cashFlowHistory(ctx context.Context, householdID string, today, horizon time.Time) (cashFlowTrend, error) {
	start := today.AddDate(0, 0, -30).Format(time.DateOnly)
	trend := cashFlowTrend{
		StartOn: start,
		EndOn:   horizon.Format(time.DateOnly),
		History: []cashHistoryPoint{},
		Dues:    []cashDue{},
	}
	// Collapse earlier postings into the first day's closing balance.
	rows, err := a.DB.QueryContext(ctx, `
		SELECT a.id, CASE WHEN e.occurred_on < ? THEN ? ELSE e.occurred_on END AS posting_day,
		       SUM(l.debit_minor - l.credit_minor)
		FROM accounts a
		JOIN journal_lines l ON l.account_code = a.ledger_code
		JOIN journal_entries e ON e.id = l.entry_id AND e.household_id = a.household_id
		WHERE a.household_id = ? AND a.kind = 'cash' AND a.status = 'active'
		  AND e.occurred_on <= ?
		GROUP BY a.id, posting_day
	`, start, start, householdID, trend.EndOn)
	if err != nil {
		return trend, err
	}
	defer rows.Close()
	for rows.Next() {
		var point cashHistoryPoint
		if err := rows.Scan(&point.AccountID, &point.On, &point.ChangeMinor); err != nil {
			return trend, err
		}
		trend.History = append(trend.History, point)
	}
	return trend, rows.Err()
}

func (a *API) cashFlowPaydays(ctx context.Context, householdID, userID string, today time.Time) (time.Time, []string, error) {
	rows, err := a.DB.QueryContext(ctx, `
		SELECT u.id, u.payday, SUBSTR(t.occurred_on, 9, 2) AS salary_day
		FROM users u
		LEFT JOIN household_user_members m ON m.user_id = u.id
		LEFT JOIN (
			SELECT t.id, t.household_id, COALESCE(a.owner_member_id,t.member_id) AS owner_id, t.occurred_on
			FROM transactions t
			JOIN accounts a ON a.id=t.account_id AND a.household_id=t.household_id AND a.kind='cash'
			JOIN categories c ON c.id=t.category_id AND c.household_id=t.household_id
			WHERE t.household_id=? AND t.type='income' AND t.status='posted' AND t.occurred_on<=?
			  AND (c.name='工资' OR c.id=?)
		) t ON t.household_id=u.household_id AND t.owner_id=m.member_id
		WHERE u.household_id=? AND u.status='active'
		GROUP BY u.id, u.payday, salary_day
		ORDER BY u.id, COUNT(t.id) DESC, salary_day
	`, householdID, today.Format(time.DateOnly), "cat_"+householdID+"_salary", householdID)
	if err != nil {
		return today, nil, err
	}
	defer rows.Close()

	horizon := today
	paydays := make([]string, 0, 3)
	var previousUser string
	for rows.Next() {
		var user string
		var configured, inferred sql.NullInt64
		if err := rows.Scan(&user, &configured, &inferred); err != nil {
			return today, nil, err
		}
		if user == previousUser {
			continue
		}
		previousUser = user
		day := 10
		if inferred.Valid && inferred.Int64 >= 1 && inferred.Int64 <= 31 {
			day = int(inferred.Int64)
		}
		if configured.Valid && configured.Int64 >= 1 && configured.Int64 <= 31 {
			day = int(configured.Int64)
		}
		if user == userID {
			thisMonth := clampDay(today.Year(), today.Month(), day)
			paydays = append(paydays, thisMonth.Format(time.DateOnly),
				clampDay(today.Year(), today.Month()+1, day).Format(time.DateOnly))
			if thisMonth.Before(today) {
				paydays = append(paydays, clampDay(today.Year(), today.Month()+2, day).Format(time.DateOnly))
			}
		}
		first := nextPaydayAfter(today, day)
		second := clampDay(first.Year(), first.Month()+1, day)
		if second.After(horizon) {
			horizon = second
		}
	}
	return horizon, paydays, rows.Err()
}
