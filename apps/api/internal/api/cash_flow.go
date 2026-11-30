package api

import (
	"context"
	"time"
)

type cashHistoryPoint struct {
	AccountID   string `json:"account_id"`
	On          string `json:"on"`
	ChangeMinor int64  `json:"change_minor"`
}

type cashDue struct {
	Name        string `json:"name"`
	On          string `json:"on"`
	AmountMinor int64  `json:"amount_minor"`
}

type cashFlowTrend struct {
	StartOn string             `json:"start_on"`
	EndOn   string             `json:"end_on"`
	History []cashHistoryPoint `json:"history"`
	Dues    []cashDue          `json:"dues"`
}

func (a *API) cashFlowHistory(ctx context.Context, householdID string, today time.Time) (cashFlowTrend, error) {
	start := today.AddDate(0, 0, -30).Format(time.DateOnly)
	trend := cashFlowTrend{
		StartOn: start,
		EndOn:   today.AddDate(0, 0, 60).Format(time.DateOnly),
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
	`, start, start, householdID, today.Format(time.DateOnly))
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
