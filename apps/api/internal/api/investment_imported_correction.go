package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	importedOperationPath        = "/api/v1/investment-holdings/{id}/imported-operations/{operation}"
	editImportedOperationRoute   = "PATCH " + importedOperationPath
	deleteImportedOperationRoute = "DELETE " + importedOperationPath
)

func (a *API) handleChangeImportedOperation(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	rawID, prefixed := strings.CutPrefix(r.PathValue("operation"), "pfm-")
	sourceID, idErr := strconv.ParseInt(rawID, 10, 64)
	deleting := r.Method == http.MethodDelete
	var in struct {
		On       string `json:"occurred_on"`
		Amount   *int64 `json:"amount_minor"`
		Price    *int64 `json:"trade_price_micros"`
		Quantity *int64 `json:"trade_quantity_micros"`
		Note     string `json:"note"`
	}
	if !prefixed || idErr != nil || sourceID <= 0 {
		writeErr(w, 404, "not_found", "导入记录不存在")
		return
	}
	if !deleting && (decode(r, &in) != nil ||
		!validDate(in.On) || in.On > a.businessDate() || in.Amount == nil || !validImportedTradeTerm(in.Price) || !validImportedTradeTerm(in.Quantity) || utf8.RuneCountInString(in.Note) > 2000) {
		writeErr(w, 400, "invalid_request", "请填写有效日期和金额，备注最多 2000 字")
		return
	}
	ctx := r.Context()
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		// Lock the source row during a concurrent PFM refresh or correction.
		query := `SELECT COALESCE(c.occurred_on,h.occurred_on), COALESCE(c.amount_minor,h.amount_minor),
			COALESCE(c.note,h.note), COALESCE(c.deleted,0)
			FROM investment_history h
			LEFT JOIN investment_history_corrections c ON c.household_id=h.household_id AND c.source_id=h.source_id
			JOIN investment_holdings i ON i.household_id=h.household_id AND i.account_id=h.account_id
				AND (i.id=h.wealth_holding_id OR i.id=h.dividend_holding_id)
			JOIN investment_accounts a ON a.household_id=h.household_id AND a.id=h.account_id
			WHERE h.household_id=? AND h.source_id=? AND i.id=? AND a.status<>'deleted'`
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var on, note string
		var amount int64
		var deleted bool
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, sourceID, r.PathValue("id")).Scan(&on, &amount, &note, &deleted); err != nil {
			return err
		}
		if deleted {
			if deleting {
				return nil
			}
			return sql.ErrNoRows
		}
		action := "investment_import_delete"
		if !deleting {
			action = "investment_import_correct"
			on, amount, note = in.On, *in.Amount, in.Note
		}
		statement := `INSERT INTO investment_history_corrections(household_id,source_id,occurred_on,amount_minor,note,deleted,trade_price_micros,trade_quantity_micros)
			VALUES(?,?,?,?,?,?,?,?)`
		if a.DB.IsMySQL() {
			statement += ` AS incoming ON DUPLICATE KEY UPDATE
				occurred_on=incoming.occurred_on,amount_minor=incoming.amount_minor,note=incoming.note,deleted=incoming.deleted,
 trade_price_micros=COALESCE(incoming.trade_price_micros,investment_history_corrections.trade_price_micros),
 trade_quantity_micros=COALESCE(incoming.trade_quantity_micros,investment_history_corrections.trade_quantity_micros)`
		} else {
			statement += ` ON CONFLICT(household_id,source_id) DO UPDATE SET
				occurred_on=excluded.occurred_on,amount_minor=excluded.amount_minor,note=excluded.note,deleted=excluded.deleted,
 trade_price_micros=COALESCE(excluded.trade_price_micros,investment_history_corrections.trade_price_micros),
 trade_quantity_micros=COALESCE(excluded.trade_quantity_micros,investment_history_corrections.trade_quantity_micros)`
		}
		if _, err := tx.ExecContext(ctx, statement, p.HouseholdID, sourceID, on, amount, note, deleting, in.Price, in.Quantity); err != nil {
			return err
		}
		return audit(ctx, tx, p, action, "investment_history", rawID, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "导入记录不存在")
	case err != nil:
		internalErr(w, err)
	case deleting:
		writeJSON(w, 200, map[string]bool{"deleted": true})
	default:
		writeJSON(w, 200, map[string]bool{"saved": true})
	}
}

func validImportedTradeTerm(value *int64) bool {
	return value == nil || (*value > 0 && *value <= 9007199254740991)
}
