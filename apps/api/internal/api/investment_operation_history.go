package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
)

type investmentHistoryEntry struct {
	ID             string `json:"id"`
	Action         string `json:"action"`
	Source         string `json:"source"`
	OccurredOn     string `json:"occurred_on"`
	CashMinor      int64  `json:"cash_minor"`
	QuantityMicros int64  `json:"quantity_micros"`
	NetCostMinor   int64  `json:"net_cost_minor"`
	Note           string `json:"note,omitempty"`
	Deletable      bool   `json:"deletable"`
}

type investmentHoldingDetail struct {
	ID                 string  `json:"id"`
	AccountID          string  `json:"account_id"`
	AccountName        string  `json:"account_name"`
	AccountKind        string  `json:"account_kind"`
	Symbol             string  `json:"symbol"`
	Name               string  `json:"name"`
	Status             string  `json:"status"`
	QuantityMicros     int64   `json:"quantity_micros"`
	PriceMicros        int64   `json:"price_micros"`
	CostMinor          int64   `json:"cost_minor"`
	NetCostMinor       int64   `json:"net_cost_minor"`
	MarketValueMinor   int64   `json:"market_value_minor"`
	UnrealizedPNLMinor int64   `json:"unrealized_pnl_minor"`
	DividendsMinor     int64   `json:"dividends_minor"`
	LastTradeOn        *string `json:"last_trade_on"`
}

// handleHoldingOperations returns the full recorded history of one holding:
// local operation rows plus pfm-imported dividend rows. Only the newest local
// operation is marked deletable; imported rows are read-only.
func (a *API) handleHoldingOperations(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	id := r.PathValue("id")
	var detail investmentHoldingDetail
	var lastTrade sql.NullString
	err := a.DB.QueryRowContext(r.Context(), `
		SELECT h.id,h.account_id,ia.name,ia.kind,h.symbol,h.name,h.status,
		       h.quantity_micros,h.price_micros,h.cost_minor,h.market_value_minor,
		       h.unrealized_pnl_minor,h.dividends_minor,h.last_trade_on,
		       COALESCE((SELECT o.net_cost_minor FROM investment_operations o
		         WHERE o.household_id=h.household_id AND o.holding_id=h.id ORDER BY o.sequence_no DESC LIMIT 1),
		         h.cost_minor-h.dividends_minor)
		FROM investment_holdings h
		JOIN investment_accounts ia ON ia.id=h.account_id AND ia.household_id=h.household_id
		WHERE h.household_id=? AND h.id=? AND ia.status<>'deleted'`,
		p.HouseholdID, id).
		Scan(&detail.ID, &detail.AccountID, &detail.AccountName, &detail.AccountKind, &detail.Symbol, &detail.Name,
			&detail.Status, &detail.QuantityMicros, &detail.PriceMicros, &detail.CostMinor, &detail.MarketValueMinor,
			&detail.UnrealizedPNLMinor, &detail.DividendsMinor, &lastTrade, &detail.NetCostMinor)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, "not_found", "持仓不存在")
		return
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	if lastTrade.Valid {
		value := lastTrade.String
		detail.LastTradeOn = &value
	}

	query := `SELECT id, action, source, occurred_on, cash_minor, quantity_micros, net_cost_minor, deletable, sort_id, note
		FROM (
			SELECT o.id, o.action, 'local' AS source, o.occurred_on, o.cash_minor,
			       o.quantity_micros, o.net_cost_minor, o.sequence_no AS sort_id,
			       CASE WHEN o.sequence_no = (SELECT MAX(latest.sequence_no) FROM investment_operations latest
			           WHERE latest.household_id=o.household_id AND latest.holding_id=o.holding_id)
			           THEN 1 ELSE 0 END AS deletable, '' AS note
			FROM investment_operations o WHERE o.household_id=? AND o.holding_id=?
			UNION ALL
			SELECT '', CASE WHEN dividend_holding_id IS NOT NULL THEN 'dividend' ELSE 'wealth_trade' END,
			       'pfm', occurred_on, amount_minor, 0, 0, source_id, 0, note
			FROM investment_history WHERE household_id=? AND account_id=?
			  AND (dividend_holding_id=? OR wealth_holding_id=?)
		) history ORDER BY occurred_on DESC, source ASC, sort_id DESC`
	args := []any{p.HouseholdID, id, p.HouseholdID, detail.AccountID, id, id}
	pageSize := 0
	if r.URL.Query().Has("page") {
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		pageSize = 5
		var sizeErr error
		if r.URL.Query().Has("page_size") {
			pageSize, sizeErr = strconv.Atoi(r.URL.Query().Get("page_size"))
		}
		if err != nil || sizeErr != nil || page < 1 || page > 1000000 || pageSize < 1 || pageSize > 50 {
			writeErr(w, 400, "invalid_page", "分页参数无效")
			return
		}
		query += " LIMIT ? OFFSET ?"
		args = append(args, pageSize+1, (page-1)*pageSize)
	}
	rows, err := a.DB.QueryContext(r.Context(), query, args...)
	if err != nil {
		internalErr(w, err)
		return
	}
	defer rows.Close()
	items := []investmentHistoryEntry{}
	for rows.Next() {
		var item investmentHistoryEntry
		var sortID int64
		if err := rows.Scan(&item.ID, &item.Action, &item.Source, &item.OccurredOn,
			&item.CashMinor, &item.QuantityMicros, &item.NetCostMinor, &item.Deletable, &sortID, &item.Note); err != nil {
			internalErr(w, err)
			return
		}
		if item.Source == "pfm" {
			item.ID = "pfm-" + strconv.FormatInt(sortID, 10)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, err)
		return
	}
	hasMore := pageSize > 0 && len(items) > pageSize
	if hasMore {
		items = items[:pageSize]
	}
	writeJSON(w, 200, map[string]any{"holding": detail, "items": items, "has_more": hasMore})
}
