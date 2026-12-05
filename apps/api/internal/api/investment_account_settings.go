package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

const maxDividendTargets = 12
const maxDividendTargetMinor = 9007199254740991

var errDividendTargetsForWealth = errors.New("dividend targets require a security account")

func (a *API) handleInvestmentAccountSettings(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	id := r.PathValue("id")
	var in struct {
		Name    string  `json:"name"`
		Targets []int64 `json:"dividend_targets_minor"`
	}
	if decode(r, &in) != nil || in.Targets == nil || len(in.Targets) > maxDividendTargets {
		writeErr(w, 400, "invalid_request", "最多可设置 12 个股息目标")
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if !validAccountName(in.Name) {
		writeErr(w, 400, "invalid_request", "账户名需为 1 至 100 个字符")
		return
	}
	slices.Sort(in.Targets)
	for i, target := range in.Targets {
		if target <= 0 || target > maxDividendTargetMinor || (i > 0 && target == in.Targets[i-1]) {
			writeErr(w, 400, "invalid_request", "股息目标须为不重复的有效正金额")
			return
		}
	}
	var storedTargets any
	if len(in.Targets) > 0 {
		data, err := json.Marshal(in.Targets)
		if err != nil {
			internalErr(w, err)
			return
		}
		storedTargets = string(data)
	}
	ctx := r.Context()
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		query := "SELECT kind FROM investment_accounts WHERE household_id=? AND id=? AND status<>'deleted'"
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var kind string
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, id).Scan(&kind); err != nil {
			return err
		}
		if kind != "security" && len(in.Targets) > 0 {
			return errDividendTargetsForWealth
		}
		if _, err := tx.ExecContext(ctx, `UPDATE investment_accounts SET display_name=?,dividend_targets_minor=?
			WHERE household_id=? AND id=?`, in.Name, storedTargets, p.HouseholdID, id); err != nil {
			return err
		}
		return audit(ctx, tx, p, "update_investment_account_settings", "investment_account", id, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "投资账户不存在")
	case errors.Is(err, errDividendTargetsForWealth):
		writeErr(w, 400, "invalid_request", "证券账户才可设置股息目标")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, in)
	}
}

func (a *API) investmentTrailingDividends(ctx context.Context, householdID string) (map[string]int64, error) {
	today := a.businessToday()
	from := clampDay(today.Year()-1, today.Month(), today.Day()).Format(time.DateOnly)
	to := today.Format(time.DateOnly)
	rows, err := a.DB.QueryContext(ctx, `WITH planned AS (
		SELECT id,household_id FROM investment_accounts
		WHERE household_id=? AND kind='security' AND status<>'deleted' AND dividend_targets_minor IS NOT NULL
	)
	SELECT o.account_id,SUM(o.cash_minor),''
	FROM planned a JOIN investment_operations o ON o.household_id=a.household_id AND o.account_id=a.id
	WHERE o.action IN ('dividend','dividend_tax') AND o.occurred_on>? AND o.occurred_on<=?
	GROUP BY o.account_id
	UNION ALL
	SELECT h.account_id,COALESCE(c.amount_minor,h.amount_minor),COALESCE(c.note,h.note)
	FROM planned a JOIN investment_history h ON h.household_id=a.household_id AND h.account_id=a.id
	LEFT JOIN investment_history_corrections c ON c.household_id=h.household_id AND c.source_id=h.source_id
	WHERE h.dividend_holding_id IS NOT NULL AND COALESCE(c.deleted,0)=0
	  AND COALESCE(c.occurred_on,h.occurred_on)>? AND COALESCE(c.occurred_on,h.occurred_on)<=?`,
		householdID, from, to, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	net := map[string]int64{}
	for rows.Next() {
		var account, note string
		var amount int64
		if err := rows.Scan(&account, &amount, &note); err != nil {
			return nil, err
		}
		net[account] += amount - pfmDividendTax(note)
	}
	return net, rows.Err()
}
