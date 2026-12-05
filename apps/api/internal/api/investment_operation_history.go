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
	Editable       bool   `json:"editable"`
	TradePrice     int64  `json:"trade_price_micros,omitempty"`
	TradeQuantity  int64  `json:"trade_quantity_micros"`
	ValuationPrice *int64 `json:"valuation_price_micros,omitempty"`
	BreakEven      *int64 `json:"break_even_micros,omitempty"`
	TradeFeeRate   *int64 `json:"trade_fee_rate_ppm"`
	GrossAmount    int64  `json:"gross_amount_minor"`
	CashAccountID  string `json:"cash_account_id,omitempty"`
	Note           string `json:"note,omitempty"`
	Deletable      bool   `json:"deletable"`
}

type investmentHoldingDetail struct {
	ID                  string  `json:"id"`
	AccountID           string  `json:"account_id"`
	AccountName         string  `json:"account_name"`
	AccountKind         string  `json:"account_kind"`
	Symbol              string  `json:"symbol"`
	Name                string  `json:"name"`
	Status              string  `json:"status"`
	QuantityMicros      int64   `json:"quantity_micros"`
	PriceMicros         int64   `json:"price_micros"`
	CostMinor           int64   `json:"cost_minor"`
	NetCostMinor        int64   `json:"net_cost_minor"`
	MarketValueMinor    int64   `json:"market_value_minor"`
	UnrealizedPNLMinor  int64   `json:"unrealized_pnl_minor"`
	DividendsMinor      int64   `json:"dividends_minor"`
	TradeFeeRate        *int64  `json:"trade_fee_rate_ppm"`
	ReconciledValuation bool    `json:"reconciled_valuation"`
	LastTradeOn         *string `json:"last_trade_on"`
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
		SELECT h.id,h.account_id,COALESCE(ia.display_name,ia.name),ia.kind,h.symbol,h.name,h.status,
		       h.quantity_micros,h.price_micros,h.cost_minor,h.market_value_minor,
		       h.unrealized_pnl_minor,h.dividends_minor,h.last_trade_on,h.trade_fee_rate_ppm,
		       COALESCE((SELECT o.net_cost_minor FROM investment_operations o
		         WHERE o.household_id=h.household_id AND o.holding_id=h.id ORDER BY o.sequence_no DESC LIMIT 1),
		         h.cost_minor-h.dividends_minor),
           EXISTS (SELECT 1 FROM investment_operations o WHERE o.household_id=h.household_id AND o.holding_id=h.id AND o.action='reconcile')
		FROM investment_holdings h
		JOIN investment_accounts ia ON ia.id=h.account_id AND ia.household_id=h.household_id
		WHERE h.household_id=? AND h.id=? AND ia.status<>'deleted'`,
		p.HouseholdID, id).
		Scan(&detail.ID, &detail.AccountID, &detail.AccountName, &detail.AccountKind, &detail.Symbol, &detail.Name,
			&detail.Status, &detail.QuantityMicros, &detail.PriceMicros, &detail.CostMinor, &detail.MarketValueMinor,
			&detail.UnrealizedPNLMinor, &detail.DividendsMinor, &lastTrade, &detail.TradeFeeRate, &detail.NetCostMinor, &detail.ReconciledValuation)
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

	query := `SELECT id, action, source, occurred_on, cash_minor, quantity_micros, net_cost_minor, deletable, sort_id, note, prior_quantity, cash_account_id, trade_price, trade_quantity, gross_amount, fee_rate, break_even, valuation_price
		FROM (
			SELECT o.id, o.action, 'local' AS source, o.occurred_on, o.cash_minor,
			       o.quantity_micros, o.net_cost_minor, o.sequence_no AS sort_id,
			       CASE WHEN o.sequence_no = (SELECT MAX(latest.sequence_no) FROM investment_operations latest
			           WHERE latest.household_id=o.household_id AND latest.holding_id=o.holding_id)
			           THEN 1 ELSE 0 END AS deletable, '' AS note,
			       COALESCE(o.opening_quantity_micros,
			         (SELECT prior.quantity_micros FROM investment_operations prior
			          WHERE prior.household_id=o.household_id AND prior.holding_id=o.holding_id
			            AND prior.sequence_no<o.sequence_no ORDER BY prior.sequence_no DESC LIMIT 1)) AS prior_quantity,
			       COALESCE((SELECT a.id FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
			           JOIN accounts a ON a.ledger_code=l.account_code
			           AND a.household_id=o.household_id AND a.kind='cash'
			           WHERE e.household_id=o.household_id AND e.id=o.entry_id LIMIT 1), '') AS cash_account_id, 0 AS trade_price, 0 AS trade_quantity, o.gross_amount_minor AS gross_amount, o.trade_fee_rate_ppm AS fee_rate, o.break_even_micros AS break_even, o.valuation_price_micros AS valuation_price
			FROM investment_operations o WHERE o.household_id=? AND o.holding_id=?
			UNION ALL
			SELECT '', CASE
			       WHEN h.dividend_holding_id IS NOT NULL THEN 'dividend'
			       WHEN h.source_action IS NOT NULL THEN h.source_action
			       WHEN h.amount_minor>0 THEN 'sell'
			       WHEN EXISTS (SELECT 1 FROM investment_history prior
			            WHERE prior.household_id=h.household_id AND prior.account_id=h.account_id
			              AND prior.wealth_holding_id=h.wealth_holding_id AND prior.amount_minor<0
			              AND COALESCE(prior.source_action,'')<>'fee'
			              AND (prior.occurred_on<h.occurred_on OR
			                   (prior.occurred_on=h.occurred_on AND prior.source_id<h.source_id))) THEN 'buy'
			       ELSE 'open'
			       END,
			       'pfm', COALESCE(c.occurred_on,h.occurred_on), COALESCE(c.amount_minor,h.amount_minor),
			       0, 0, h.source_id, 0, COALESCE(c.note,h.note), NULL, '', COALESCE(c.trade_price_micros,0), COALESCE(c.trade_quantity_micros,0), NULL, NULL, NULL, NULL
			FROM investment_history h
			LEFT JOIN investment_history_corrections c ON c.household_id=h.household_id AND c.source_id=h.source_id
			WHERE h.household_id=? AND h.account_id=? AND COALESCE(c.deleted,0)=0
			  AND (h.dividend_holding_id=? OR h.wealth_holding_id=?)
		) history ORDER BY occurred_on DESC, source ASC, sort_id DESC`
	args := []any{p.HouseholdID, id, p.HouseholdID, detail.AccountID, id, id}
	pageSize, totalPages, currentPage := 0, 0, 1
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
		var total int
		if err := a.DB.QueryRowContext(r.Context(), `SELECT
          (SELECT COUNT(*) FROM investment_operations WHERE household_id=? AND holding_id=?) +
          (SELECT COUNT(*) FROM investment_history h
           LEFT JOIN investment_history_corrections c ON c.household_id=h.household_id AND c.source_id=h.source_id
           WHERE h.household_id=? AND h.account_id=? AND COALESCE(c.deleted,0)=0
             AND (h.dividend_holding_id=? OR h.wealth_holding_id=?))`, args...).Scan(&total); err != nil {
			internalErr(w, err)
			return
		}
		totalPages = max(1, (total+pageSize-1)/pageSize)
		currentPage = min(page, totalPages)
		query += " LIMIT ? OFFSET ?"
		args = append(args, pageSize+1, (currentPage-1)*pageSize)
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
		var priorQuantity, grossAmount sql.NullInt64
		if err := rows.Scan(&item.ID, &item.Action, &item.Source, &item.OccurredOn,
			&item.CashMinor, &item.QuantityMicros, &item.NetCostMinor, &item.Deletable, &sortID, &item.Note, &priorQuantity, &item.CashAccountID, &item.TradePrice, &item.TradeQuantity, &grossAmount, &item.TradeFeeRate, &item.BreakEven, &item.ValuationPrice); err != nil {
			internalErr(w, err)
			return
		}
		if item.Source == "pfm" {
			item.ID = "pfm-" + strconv.FormatInt(sortID, 10)
		}
		item.Editable = item.Source == "pfm" || p.Role != "viewer"
		item.Deletable = item.Source == "pfm" || (p.Role != "viewer" && item.Deletable)
		if item.Editable && item.Source == "local" {
			if grossAmount.Valid {
				item.GrossAmount = grossAmount.Int64
			} else {
				item.GrossAmount = grossInvestmentAmount(item.Action, item.CashMinor)
			}
			switch item.Action {
			case "open":
				item.TradeQuantity = item.QuantityMicros
			case "buy":
				if priorQuantity.Valid {
					item.TradeQuantity = item.QuantityMicros - priorQuantity.Int64
				}
			case "sell":
				if priorQuantity.Valid {
					item.TradeQuantity = priorQuantity.Int64 - item.QuantityMicros
				}
			}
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
	writeJSON(w, 200, map[string]any{"holding": detail, "items": items, "has_more": hasMore, "page": currentPage, "total_pages": totalPages})
}

// grossInvestmentAmount recovers the original amount from cash after fees.
// A sell can have two adjacent gross candidates when the rounded fee increases.
func grossInvestmentAmount(action string, cash int64) int64 {
	if !tradeInvestmentAction(action) {
		if cash < 0 {
			return -cash
		}
		return cash
	}
	if action != "sell" {
		cash = -cash
	}
	// Recover the amount exactly when the fee can be reversed unambiguously.
	low, high := int64(1), int64(1<<63-1)
	for low <= high {
		guess := low + (high-low)/2
		fee := investmentTradeFee(action, guess)
		var target int64
		if action == "sell" {
			target = guess - fee
		} else {
			// Compare without adding a fee to an amount near MaxInt64.
			if fee > cash || guess > cash-fee {
				high = guess - 1
				continue
			}
			target = guess + fee
		}
		switch {
		case target < cash:
			if guess == high {
				return 0
			}
			low = guess + 1
		case target > cash:
			high = guess - 1
		default:
			if action == "sell" && ((guess < high && guess+1-investmentTradeFee(action, guess+1) == cash) ||
				(guess > 1 && guess-1-investmentTradeFee(action, guess-1) == cash)) {
				return 0
			}
			return guess
		}
	}
	return 0
}
