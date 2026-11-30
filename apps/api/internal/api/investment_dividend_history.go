package api

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strconv"
	"tinynest/api/internal/money"
)

type holdingOperation struct {
	ID          string `json:"id"`
	Action      string `json:"action"`
	On          string `json:"on"`
	Cash        int64  `json:"cash_minor"`
	Quantity    int64  `json:"quantity_micros"`
	NetCost     int64  `json:"net_cost_minor"`
	opening     sql.NullInt64
	importedTax int64
}

type holdingDividendYear struct {
	Year      string `json:"year"`
	Dividends int64  `json:"dividends_minor"`
	Invested  int64  `json:"invested_minor"`
	Yield     *int64 `json:"yield_bp"`
}

func (a *API) holdingOperations(ctx context.Context, householdID string) (map[string][]holdingOperation, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT o.holding_id,o.id,o.action,o.occurred_on,o.cash_minor,o.quantity_micros,
		o.net_cost_minor,o.opening_investment_minor
		FROM investment_operations o JOIN investment_holdings h ON h.id=o.holding_id AND h.household_id=o.household_id
		WHERE o.household_id=? AND (h.status='active' OR EXISTS (
			SELECT 1 FROM investment_history d WHERE d.household_id=h.household_id
			  AND d.account_id=h.account_id AND d.dividend_holding_id=h.id
		))
		ORDER BY o.holding_id,o.sequence_no`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string][]holdingOperation{}
	for rows.Next() {
		var id string
		var op holdingOperation
		if err := rows.Scan(&id, &op.ID, &op.Action, &op.On, &op.Cash, &op.Quantity, &op.NetCost, &op.opening); err != nil {
			return nil, err
		}
		result[id] = append(result[id], op)
	}
	return result, rows.Err()
}

type dividendPosition struct {
	accountID string
	holdingID string
}

func (a *API) importedHoldingDividends(ctx context.Context, householdID string) (map[dividendPosition][]holdingOperation, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT account_id,dividend_holding_id,source_id,occurred_on,amount_minor,note
		FROM investment_history WHERE household_id=? AND dividend_holding_id IS NOT NULL
		ORDER BY occurred_on,source_id`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[dividendPosition][]holdingOperation{}
	for rows.Next() {
		var position dividendPosition
		var source int64
		var note string
		op := holdingOperation{Action: "dividend"}
		if err := rows.Scan(&position.accountID, &position.holdingID, &source, &op.On, &op.Cash, &note); err != nil {
			return nil, err
		}
		op.ID = "pfm-" + strconv.FormatInt(source, 10)
		op.importedTax = pfmDividendTax(note)
		result[position] = append(result[position], op)
	}
	return result, rows.Err()
}

var pfmDividendTaxPattern = regexp.MustCompile(`\[股息差别税:([^\]]+)\]`)

func pfmDividendTax(note string) int64 {
	match := pfmDividendTaxPattern.FindStringSubmatch(note)
	if match == nil {
		return 0
	}
	tax, err := money.ParseYuan(match[1])
	if err != nil || tax <= 0 {
		return 0
	}
	return int64(tax)
}

func dividendBasisPoints(amount, investment int64) *int64 {
	if investment <= 0 {
		return nil
	}
	result := invBasisPoints(amount, investment)
	return &result
}

func summarizeHoldingDividends(holding *investmentHoldingDTO, operations, imported []holdingOperation, today string) {
	opening := holding.CostMinor
	if len(operations) > 0 {
		first := operations[0]
		switch {
		case first.opening.Valid:
			opening = first.opening.Int64
		case first.Action == "open":
			opening = 0
		default:
			// Legacy operations can infer the initial cost from the first resulting cost and cash.
			opening = first.NetCost + first.Cash
		}
	}
	opening = max(0, opening)
	buys := map[string]int64{}
	dividends := map[string]int64{}
	years := map[string]bool{today[:4]: true}
	holding.DividendInvestedMinor = opening
	holding.ObservedDividendsMinor = holding.DividendsMinor
	var importedTotal, importedTax int64
	for _, op := range imported {
		if len(op.On) < 4 {
			continue
		}
		year := op.On[:4]
		years[year] = true
		dividends[year] += op.Cash - op.importedTax
		importedTax += op.importedTax
		importedTotal += op.Cash
	}
	// The imported snapshot may already include some source dividends. Add
	// separately recorded local cash movements only after reconciling the baseline.
	var localTotal int64
	for _, op := range operations {
		if len(op.On) < 4 {
			continue
		}
		year := op.On[:4]
		switch op.Action {
		case "open", "buy":
			buys[year] -= op.Cash
			holding.DividendInvestedMinor -= op.Cash
		case "dividend", "dividend_tax":
			years[year] = true
			dividends[year] += op.Cash
			localTotal += op.Cash
		}
	}
	if importedTotal > 0 {
		holding.ObservedDividendsMinor = max(holding.DividendsMinor-localTotal, importedTotal) + localTotal - importedTax
	}
	holding.RecordedDividendYieldBP = dividendBasisPoints(holding.ObservedDividendsMinor, holding.DividendInvestedMinor)
	for year := range years {
		invested := opening
		for tradeYear, amount := range buys {
			if tradeYear <= year {
				invested += amount
			}
		}
		holding.DividendYears = append(holding.DividendYears, holdingDividendYear{
			Year: year, Dividends: dividends[year], Invested: invested, Yield: dividendBasisPoints(dividends[year], invested),
		})
	}
	sort.Slice(holding.DividendYears, func(i, j int) bool { return holding.DividendYears[i].Year > holding.DividendYears[j].Year })
	history := append([]holdingOperation{}, operations...)
	for _, op := range imported {
		if op.importedTax > 0 {
			history = append(history, holdingOperation{ID: op.ID + "-tax", Action: "dividend_tax", On: op.On, Cash: -op.importedTax})
		}
		history = append(history, op)
	}
	sort.SliceStable(history, func(i, j int) bool { return history[i].On > history[j].On })
	holding.RecentOperations = history[:min(len(history), 12)]
}
