package api

import (
	"database/sql"
	"errors"
	"net/http"
)

const tradeFeeRateScale int64 = 1_000_000

func (a *API) handleHoldingTradeFee(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	id := r.PathValue("id")
	var in struct {
		Rate *int64 `json:"rate_ppm"`
	}
	if decode(r, &in) != nil || (in.Rate != nil && (*in.Rate < 0 || *in.Rate > tradeFeeRateScale)) {
		writeErr(w, 400, "invalid_request", "交易费率须在 0% 至 100% 之间")
		return
	}
	ctx := r.Context()
	err := a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		query := `SELECT h.id FROM investment_holdings h
   JOIN investment_accounts a ON a.household_id=h.household_id AND a.id=h.account_id
   WHERE h.household_id=? AND h.id=? AND a.status='active'`
		if a.DB.IsMySQL() {
			query += " FOR UPDATE"
		}
		var matched string
		if err := tx.QueryRowContext(ctx, query, p.HouseholdID, id).Scan(&matched); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE investment_holdings SET trade_fee_rate_ppm=? WHERE household_id=? AND id=?", in.Rate, p.HouseholdID, id); err != nil {
			return err
		}
		return audit(ctx, tx, p, "update_investment_trade_fee", "investment_holding", id, "{}")
	})
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeErr(w, 404, "not_found", "持仓不存在")
	case err != nil:
		internalErr(w, err)
	default:
		writeJSON(w, 200, map[string]*int64{"rate_ppm": in.Rate})
	}
}
