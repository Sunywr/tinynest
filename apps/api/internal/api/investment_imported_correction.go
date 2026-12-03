package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const editImportedOperationRoute = "PATCH /api/v1/investment-holdings/{id}/imported-operations/{operation}"

func (a *API) handleEditImportedOperation(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	rawID, prefixed := strings.CutPrefix(r.PathValue("operation"), "pfm-")
	sourceID, idErr := strconv.ParseInt(rawID, 10, 64)
	var in struct {
		On     string `json:"occurred_on"`
		Amount *int64 `json:"amount_minor"`
		Note   string `json:"note"`
	}
	if !prefixed || idErr != nil || sourceID <= 0 || decode(r, &in) != nil ||
		!validDate(in.On) || in.On > a.businessDate() || in.Amount == nil || utf8.RuneCountInString(in.Note) > 2000 {
		writeErr(w, 400, "invalid_request", "请填写有效日期和金额，备注最多 2000 字")
		return
	}
	ctx := r.Context()
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		// Lock the source row during a concurrent PFM refresh or correction.
		query := `SELECT h.source_id FROM investment_history h
			JOIN investment_holdings i ON i.household_id=h.household_id AND i.account_id=h.account_id
				AND (i.id=h.wealth_holding_id OR i.id=h.dividend_holding_id)
			JOIN investment_accounts a ON a.household_id=h.household_id AND a.id=h.account_id
			WHERE h.household_id=? AND h.source_id=? AND i.id=? AND a.status<>'deleted'`
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var existing int64
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, sourceID, r.PathValue("id")).Scan(&existing); err != nil {
			return err
		}
		statement := `INSERT INTO investment_history_corrections(household_id,source_id,occurred_on,amount_minor,note)
			VALUES(?,?,?,?,?)`
		if a.DB.IsMySQL() {
			statement += ` AS incoming ON DUPLICATE KEY UPDATE
				occurred_on=incoming.occurred_on,amount_minor=incoming.amount_minor,note=incoming.note`
		} else {
			statement += ` ON CONFLICT(household_id,source_id) DO UPDATE SET
				occurred_on=excluded.occurred_on,amount_minor=excluded.amount_minor,note=excluded.note`
		}
		if _, err := tx.ExecContext(ctx, statement, p.HouseholdID, sourceID, in.On, *in.Amount, in.Note); err != nil {
			return err
		}
		return audit(ctx, tx, p, "investment_import_correct", "investment_history", rawID, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "导入记录不存在")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}
