package api

import (
	"database/sql"
	"errors"
	"net/http"
)

func (a *API) handleManualDividendYield(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	id := r.PathValue("id")
	ctx := r.Context()
	var in struct {
		BP *int64 `json:"yield_bp"`
	}
	if decode(r, &in) != nil || (in.BP != nil && (*in.BP < 0 || *in.BP > 100000)) {
		writeErr(w, 400, "invalid_request", "股息率须在 0% 至 1000% 之间")
		return
	}
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		query := `SELECT id FROM investment_holdings WHERE household_id=? AND id=? AND status='active'`
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var matched string
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, id).Scan(&matched); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM investment_manual_yields WHERE household_id=? AND holding_id=?`, p.HouseholdID, id); err != nil {
			return err
		}
		if in.BP != nil {
			if _, err := tx.ExecContext(ctx, `INSERT INTO investment_manual_yields(household_id,holding_id,yield_bp) VALUES(?,?,?)`, p.HouseholdID, id, *in.BP); err != nil {
				return err
			}
		}
		return audit(ctx, tx, p, "update_manual_dividend_yield", "investment_holding", id, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "持仓不存在")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]any{"yield_bp": in.BP})
	}
}
