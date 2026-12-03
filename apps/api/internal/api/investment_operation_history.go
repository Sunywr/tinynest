package api

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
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

	items := []investmentHistoryEntry{}
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id,action,occurred_on,cash_minor,quantity_micros,net_cost_minor,sequence_no
		FROM investment_operations WHERE household_id=? AND holding_id=? ORDER BY sequence_no DESC`,
		p.HouseholdID, id)
	if err != nil {
		internalErr(w, err)
		return
	}
	for rows.Next() {
		var item investmentHistoryEntry
		var sequence int64
		item.Source = "local"
		if err := rows.Scan(&item.ID, &item.Action, &item.OccurredOn, &item.CashMinor, &item.QuantityMicros, &item.NetCostMinor, &sequence); err != nil {
			_ = rows.Close()
			internalErr(w, err)
			return
		}
		item.Deletable = len(items) == 0
		items = append(items, item)
	}
	if err := rows.Close(); err != nil {
		internalErr(w, err)
		return
	}

	imported, err := a.DB.QueryContext(r.Context(), `SELECT source_id,occurred_on,amount_minor
		FROM investment_history WHERE household_id=? AND dividend_holding_id=? ORDER BY occurred_on DESC,source_id DESC`,
		p.HouseholdID, id)
	if err != nil {
		internalErr(w, err)
		return
	}
	for imported.Next() {
		var source, amount int64
		var item investmentHistoryEntry
		item.Action, item.Source = "dividend", "pfm"
		if err := imported.Scan(&source, &item.OccurredOn, &amount); err != nil {
			_ = imported.Close()
			internalErr(w, err)
			return
		}
		item.ID = "pfm-" + strconv.FormatInt(source, 10)
		item.CashMinor = amount
		items = append(items, item)
	}
	if err := imported.Close(); err != nil {
		internalErr(w, err)
		return
	}

	sort.SliceStable(items, func(i, j int) bool {
		if items[i].OccurredOn != items[j].OccurredOn {
			return items[i].OccurredOn > items[j].OccurredOn
		}
		return items[i].Source == "local" && items[j].Source != "local"
	})
	writeJSON(w, 200, map[string]any{"holding": detail, "items": items})
}
