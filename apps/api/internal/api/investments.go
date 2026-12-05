package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"sort"
	"strings"
)

// Investment valuations stay in the investment tables. Locally recorded cash
// transfers are derived from journal lines and added to the snapshot cash.

type annualReturnPoint struct {
	On string `json:"on"`
	BP int64  `json:"bp"`
}

type investmentHoldingDTO struct {
	reconciledValuation     bool
	ObservedDividendsMinor  int64                 `json:"observed_dividends_minor"`
	DividendInvestedMinor   int64                 `json:"dividend_invested_minor"`
	RecordedDividendYieldBP *int64                `json:"recorded_dividend_yield_bp"`
	DividendYears           []holdingDividendYear `json:"dividend_years,omitempty"`
	RecentOperations        []holdingOperation    `json:"recent_operations,omitempty"`
	ManualDividendYieldBP   *int64                `json:"manual_dividend_yield_bp"`
	AnnualReturns           []annualReturnPoint   `json:"annual_returns,omitempty"`
	ID                      string                `json:"id"`
	Symbol                  string                `json:"symbol"`
	Name                    string                `json:"name"`
	AssetClass              string                `json:"asset_class"`
	AssetLabel              string                `json:"asset_label"`
	QuantityMicros          int64                 `json:"quantity_micros"`
	PriceMicros             int64                 `json:"price_micros"`
	CostMinor               int64                 `json:"cost_minor"`
	NetCostMinor            int64                 `json:"net_cost_minor"`
	MarketValueMinor        int64                 `json:"market_value_minor"`
	UnrealizedPNLMinor      int64                 `json:"unrealized_pnl_minor"`
	ReturnBP                int64                 `json:"return_bp"`
	DividendsMinor          int64                 `json:"dividends_minor"`
	TotalReturnMinor        int64                 `json:"total_return_minor"`
	TotalReturnBP           int64                 `json:"total_return_bp"`
	DividendYieldBP         int64                 `json:"dividend_yield_bp"`
	LastTradeOn             *string               `json:"last_trade_on"`
	LastTradePNLMinor       int64                 `json:"last_trade_pnl_minor"`
	LastTradeReturnBP       int64                 `json:"last_trade_return_bp"`
	WeightBP                int64                 `json:"weight_bp"`
}

type investmentAccountDTO struct {
	ID                 string                 `json:"id"`
	Kind               string                 `json:"kind"`
	Name               string                 `json:"name"`
	NameOverridden     bool                   `json:"name_overridden,omitempty"`
	Institution        string                 `json:"institution"`
	OwnerMemberID      string                 `json:"owner_member_id"`
	OwnerName          string                 `json:"owner_name"`
	Status             string                 `json:"status"`
	CashMinor          int64                  `json:"cash_minor"`
	HoldingsValueMinor int64                  `json:"holdings_value_minor"`
	MarketValueMinor   int64                  `json:"market_value_minor"`
	CostMinor          int64                  `json:"cost_minor"`
	UnrealizedPNLMinor int64                  `json:"unrealized_pnl_minor"`
	DividendsMinor     int64                  `json:"dividends_minor"`
	ReturnMinor        int64                  `json:"return_minor"`
	ReturnBP           int64                  `json:"return_bp"`
	DividendYieldBP    int64                  `json:"dividend_yield_bp"`
	DividendTargets    []int64                `json:"dividend_targets_minor,omitempty"`
	TrailingDividends  *int64                 `json:"trailing_dividends_minor,omitempty"`
	HoldingCount       int64                  `json:"holding_count"`
	Holdings           []investmentHoldingDTO `json:"holdings"`
}

type investmentOwnerDTO struct {
	OwnerMemberID    string `json:"owner_member_id"`
	OwnerName        string `json:"owner_name"`
	MarketValueMinor int64  `json:"market_value_minor"`
	CostMinor        int64  `json:"cost_minor"`
	ReturnMinor      int64  `json:"return_minor"`
	ReturnBP         int64  `json:"return_bp"`
	DividendsMinor   int64  `json:"dividends_minor"`
	DividendYieldBP  int64  `json:"dividend_yield_bp"`
	HoldingCount     int64  `json:"holding_count"`
}

type investmentKindDTO struct {
	Kind             string `json:"kind"`
	Label            string `json:"label"`
	MarketValueMinor int64  `json:"market_value_minor"`
	CostMinor        int64  `json:"cost_minor"`
	ReturnMinor      int64  `json:"return_minor"`
	ReturnBP         int64  `json:"return_bp"`
	DividendsMinor   int64  `json:"dividends_minor"`
	DividendYieldBP  int64  `json:"dividend_yield_bp"`
	HoldingCount     int64  `json:"holding_count"`
}

type investmentAssetClassDTO struct {
	AssetClass       string `json:"asset_class"`
	Label            string `json:"label"`
	MarketValueMinor int64  `json:"market_value_minor"`
	CostMinor        int64  `json:"cost_minor"`
	ReturnMinor      int64  `json:"return_minor"`
	ReturnBP         int64  `json:"return_bp"`
	DividendsMinor   int64  `json:"dividends_minor"`
	DividendYieldBP  int64  `json:"dividend_yield_bp"`
	WeightBP         int64  `json:"weight_bp"`
	HoldingCount     int64  `json:"holding_count"`
}

type investmentTopHoldingDTO struct {
	ID               string `json:"id"`
	Symbol           string `json:"symbol"`
	Name             string `json:"name"`
	AccountID        string `json:"account_id"`
	AccountName      string `json:"account_name"`
	OwnerMemberID    string `json:"owner_member_id"`
	OwnerName        string `json:"owner_name"`
	MarketValueMinor int64  `json:"market_value_minor"`
	TotalReturnMinor int64  `json:"total_return_minor"`
	TotalReturnBP    int64  `json:"total_return_bp"`
	DividendYieldBP  int64  `json:"dividend_yield_bp"`
}

type investmentPageItem struct {
	AccountID string               `json:"account_id"`
	Holding   investmentHoldingDTO `json:"holding"`
}

type investmentStockPosition struct {
	Symbol         string `json:"symbol"`
	Name           string `json:"name"`
	QuantityMicros int64  `json:"quantity_micros"`
	CostMinor      int64  `json:"cost_minor"`
}

type dividendReminder struct {
	ID            string `json:"id"`
	AccountID     string `json:"account_id"`
	HoldingID     string `json:"holding_id"`
	Name          string `json:"name"`
	Symbol        string `json:"symbol"`
	RecordOn      string `json:"record_on"`
	PayableOn     string `json:"payable_on"`
	ExpectedMinor int64  `json:"expected_minor"`
}

type investmentOverviewDTO struct {
	History                 *[]investmentHistoryItem  `json:"history,omitempty"`
	HistoryPage             int                       `json:"history_page,omitempty"`
	HistoryPages            int                       `json:"history_pages,omitempty"`
	Monthly                 []investmentMonth         `json:"monthly,omitempty"`
	DividendReminders       []dividendReminder        `json:"dividend_reminders,omitempty"`
	StockPositions          []investmentStockPosition `json:"stock_positions,omitempty"`
	PageItems               *[]investmentPageItem     `json:"page_items,omitempty"`
	Page                    int                       `json:"page,omitempty"`
	TotalCostMinor          int64                     `json:"total_cost_minor"`
	TotalHoldingsValueMinor int64                     `json:"total_holdings_value_minor"`
	TotalCashMinor          int64                     `json:"total_cash_minor"`
	TotalMarketValueMinor   int64                     `json:"total_market_value_minor"`
	TotalUnrealizedPNLMinor int64                     `json:"total_unrealized_pnl_minor"`
	TotalDividendsMinor     int64                     `json:"total_dividends_minor"`
	TotalReturnMinor        int64                     `json:"total_return_minor"`
	TotalReturnBP           int64                     `json:"total_return_bp"`
	TotalDividendYieldBP    int64                     `json:"total_dividend_yield_bp"`
	HoldingCount            int64                     `json:"holding_count"`
	AccountCount            int64                     `json:"account_count"`
	Accounts                []investmentAccountDTO    `json:"accounts"`
	ByOwner                 []investmentOwnerDTO      `json:"by_owner"`
	ByKind                  []investmentKindDTO       `json:"by_kind"`
	ByAssetClass            []investmentAssetClassDTO `json:"by_asset_class"`
	TopHoldings             []investmentTopHoldingDTO `json:"top_holdings"`
}

func invBasisPoints(part, total int64) int64 {
	if total == 0 {
		return 0
	}
	return part * 10000 / total
}

func investmentKindLabel(kind string) string {
	if kind == "security" {
		return "证券"
	}
	if kind == "wealth" {
		return "理财"
	}
	return kind
}

func (a *API) investmentOverview(ctx context.Context, householdID, query string) (*investmentOverviewDTO, error) {
	accounts := []investmentAccountDTO{}
	accountIndex := map[string]int{}
	rows, err := a.DB.QueryContext(ctx, `
		SELECT ia.id, ia.kind, COALESCE(ia.display_name,ia.name), ia.display_name IS NOT NULL,
		       ia.dividend_targets_minor, COALESCE(ia.institution,''),
		       COALESCE(ia.owner_member_id,''), COALESCE(hm.name,''),
		       ia.status, ia.cash_minor + COALESCE((
		         SELECT SUM(l.debit_minor-l.credit_minor) FROM journal_lines l
		         JOIN journal_entries e ON e.id=l.entry_id
		         WHERE e.household_id=ia.household_id AND e.biz_type='investment_transfer'
		           AND l.account_code=CONCAT('1020:', ia.id)
		       ),0), ia.dividends_minor,
		       COALESCE((SELECT SUM(h.dividends_minor) FROM investment_holdings h
		         WHERE h.household_id=ia.household_id AND h.account_id=ia.id),0)
		FROM investment_accounts ia
		LEFT JOIN household_members hm ON hm.id=ia.owner_member_id
		WHERE ia.household_id=? AND ia.status<>'deleted'
		ORDER BY CASE ia.kind WHEN 'security' THEN 0 ELSE 1 END, COALESCE(ia.display_name,ia.name), ia.id`,
		householdID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v investmentAccountDTO
		var holdingDividends int64
		var targets sql.NullString
		if err := rows.Scan(&v.ID, &v.Kind, &v.Name, &v.NameOverridden, &targets, &v.Institution, &v.OwnerMemberID, &v.OwnerName,
			&v.Status, &v.CashMinor, &v.DividendsMinor, &holdingDividends); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if targets.Valid {
			if err := json.Unmarshal([]byte(targets.String), &v.DividendTargets); err != nil {
				_ = rows.Close()
				return nil, err
			}
		}
		v.DividendsMinor = max(v.DividendsMinor, holdingDividends)
		v.Holdings = []investmentHoldingDTO{}
		accountIndex[v.ID] = len(accounts)
		accounts = append(accounts, v)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	holdings := []investmentHoldingDTO{}
	holder := []string{}
	statuses := []string{}
	hrows, err := a.DB.QueryContext(ctx, `
		SELECT h.id, h.account_id, h.status, h.symbol, h.name, h.asset_class, h.asset_label,
		       h.quantity_micros, h.price_micros, h.cost_minor, h.market_value_minor,
		       h.unrealized_pnl_minor, h.return_bp, h.dividends_minor, h.dividend_yield_bp,
		       h.last_trade_on, h.last_trade_pnl_minor, h.last_trade_return_bp,
		       COALESCE((SELECT o.net_cost_minor FROM investment_operations o
		         WHERE o.household_id=h.household_id AND o.holding_id=h.id ORDER BY o.sequence_no DESC LIMIT 1),
		         h.cost_minor-h.dividends_minor), y.yield_bp,
           EXISTS (SELECT 1 FROM investment_operations o WHERE o.household_id=h.household_id AND o.holding_id=h.id AND o.action='reconcile')
		FROM investment_holdings h
		JOIN investment_accounts ia ON ia.id=h.account_id AND ia.household_id=h.household_id
		LEFT JOIN investment_manual_yields y ON y.household_id=h.household_id AND y.holding_id=h.id
		WHERE h.household_id=? AND ia.status<>'deleted' AND (h.status='active' OR EXISTS (
			SELECT 1 FROM investment_history d WHERE d.household_id=h.household_id
			  AND d.account_id=h.account_id AND d.dividend_holding_id=h.id
		))
		ORDER BY h.market_value_minor DESC, h.symbol, h.id`,
		householdID)
	if err != nil {
		return nil, err
	}
	for hrows.Next() {
		var v investmentHoldingDTO
		var accountID, status string
		var lastTrade sql.NullString
		if err := hrows.Scan(&v.ID, &accountID, &status, &v.Symbol, &v.Name, &v.AssetClass, &v.AssetLabel,
			&v.QuantityMicros, &v.PriceMicros, &v.CostMinor, &v.MarketValueMinor,
			&v.UnrealizedPNLMinor, &v.ReturnBP, &v.DividendsMinor, &v.DividendYieldBP,
			&lastTrade, &v.LastTradePNLMinor, &v.LastTradeReturnBP, &v.NetCostMinor, &v.ManualDividendYieldBP, &v.reconciledValuation); err != nil {
			_ = hrows.Close()
			return nil, err
		}
		if lastTrade.Valid {
			s := lastTrade.String
			v.LastTradeOn = &s
		}
		v.ReturnBP = invBasisPoints(v.UnrealizedPNLMinor, v.CostMinor)
		v.DividendYieldBP = invBasisPoints(v.DividendsMinor, v.CostMinor)
		v.TotalReturnMinor = v.UnrealizedPNLMinor + v.DividendsMinor
		v.TotalReturnBP = invBasisPoints(v.TotalReturnMinor, v.CostMinor)
		if v.AssetLabel == "" {
			v.AssetLabel = v.AssetClass
		}
		if v.AssetLabel == "" {
			v.AssetLabel = "其他"
		}
		holdings = append(holdings, v)
		holder = append(holder, accountID)
		statuses = append(statuses, status)
	}
	if err := hrows.Close(); err != nil {
		return nil, err
	}

	// The assets table search matches holding names, symbols and account names.
	// The overview is small enough to filter in Go, which keeps MySQL/SQLite
	// case-insensitive matching consistent without dialect-specific collations.
	if query != "" {
		needle := strings.ToLower(query)
		matchedAccounts := map[string]bool{}
		keptHoldings := holdings[:0]
		keptHolder := holder[:0]
		keptStatuses := statuses[:0]
		for i, h := range holdings {
			account := accounts[accountIndex[holder[i]]]
			if strings.Contains(strings.ToLower(h.Name), needle) ||
				strings.Contains(strings.ToLower(h.Symbol), needle) ||
				strings.Contains(strings.ToLower(account.Name), needle) {
				keptHoldings = append(keptHoldings, h)
				keptHolder = append(keptHolder, holder[i])
				keptStatuses = append(keptStatuses, statuses[i])
				matchedAccounts[holder[i]] = true
			}
		}
		holdings, holder, statuses = keptHoldings, keptHolder, keptStatuses
		filtered := accounts[:0]
		accountIndex = map[string]int{}
		for _, account := range accounts {
			if !matchedAccounts[account.ID] && !strings.Contains(strings.ToLower(account.Name), needle) {
				continue
			}
			accountIndex[account.ID] = len(filtered)
			filtered = append(filtered, account)
		}
		accounts = filtered
	}

	annualRows, err := a.DB.QueryContext(ctx, `
		SELECT r.holding_id, r.observed_on, r.annual_return_bp
		FROM investment_annual_returns r
		JOIN investment_holdings h ON h.id=r.holding_id
		JOIN investment_accounts ia ON ia.id=h.account_id AND ia.household_id=h.household_id
		WHERE h.household_id=? AND h.status='active' AND ia.status<>'deleted' AND ia.kind='wealth'
		  AND r.observed_on>=?
		ORDER BY r.holding_id, r.observed_on`, householdID,
		a.businessToday().AddDate(0, 0, -89).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer annualRows.Close()
	annualByHolding := make(map[string][]annualReturnPoint)
	for annualRows.Next() {
		var id string
		var point annualReturnPoint
		if err := annualRows.Scan(&id, &point.On, &point.BP); err != nil {
			return nil, err
		}
		annualByHolding[id] = append(annualByHolding[id], point)
	}
	if err := annualRows.Err(); err != nil {
		return nil, err
	}
	if err := annualRows.Close(); err != nil {
		return nil, err
	}

	operations, err := a.holdingOperations(ctx, householdID)
	if err != nil {
		return nil, err
	}
	importedDividends, err := a.importedHoldingDividends(ctx, householdID)
	if err != nil {
		return nil, err
	}

	today := a.businessDate()

	// Attach holdings and compute account-level aggregates.
	for i := range holdings {
		idx, ok := accountIndex[holder[i]]
		if !ok {
			continue
		}
		acc := &accounts[idx]
		h := holdings[i]
		position := dividendPosition{accountID: acc.ID, holdingID: h.ID}
		summarizeHoldingDividends(&h, operations[h.ID], importedDividends[position], today)
		delete(importedDividends, position)
		// The account total already includes its snapshot dividends.
		acc.DividendsMinor += h.ObservedDividendsMinor - h.DividendsMinor
		if statuses[i] != "active" {
			continue
		}
		h.DividendsMinor = h.ObservedDividendsMinor
		if h.reconciledValuation {
			// A broker-reconciled basis is already net of historical distributions.
			h.UnrealizedPNLMinor = h.MarketValueMinor - h.NetCostMinor - h.DividendsMinor
			h.ReturnBP = invBasisPoints(h.UnrealizedPNLMinor, h.CostMinor)
		}
		h.DividendYieldBP = invBasisPoints(h.DividendsMinor, h.CostMinor)
		h.TotalReturnMinor = h.UnrealizedPNLMinor + h.DividendsMinor
		h.TotalReturnBP = invBasisPoints(h.TotalReturnMinor, h.CostMinor)
		h.AnnualReturns = annualByHolding[h.ID]
		if h.MarketValueMinor > 0 {
			// Weight is filled after the account total is known below.
			h.WeightBP = 0
		}
		acc.Holdings = append(acc.Holdings, h)
		acc.HoldingsValueMinor += h.MarketValueMinor
		acc.CostMinor += h.CostMinor
		acc.UnrealizedPNLMinor += h.UnrealizedPNLMinor
	}
	// Positions without a snapshot have no dividends in the account baseline.
	for position, dividends := range importedDividends {
		if idx, ok := accountIndex[position.accountID]; ok {
			for _, dividend := range dividends {
				accounts[idx].DividendsMinor += dividend.Cash - dividend.importedTax
			}
		}
	}
	if slices.ContainsFunc(accounts, func(acc investmentAccountDTO) bool { return len(acc.DividendTargets) > 0 }) {
		net, err := a.investmentTrailingDividends(ctx, householdID)
		if err != nil {
			return nil, err
		}
		for i := range accounts {
			if len(accounts[i].DividendTargets) > 0 {
				amount := net[accounts[i].ID]
				accounts[i].TrailingDividends = &amount
			}
		}
	}
	for i := range accounts {
		acc := &accounts[i]
		acc.HoldingCount = int64(len(acc.Holdings))
		acc.MarketValueMinor = acc.CashMinor + acc.HoldingsValueMinor
		acc.ReturnMinor = acc.UnrealizedPNLMinor + acc.DividendsMinor
		acc.ReturnBP = invBasisPoints(acc.ReturnMinor, acc.CostMinor)
		acc.DividendYieldBP = invBasisPoints(acc.DividendsMinor, acc.CostMinor)
		for j := range acc.Holdings {
			acc.Holdings[j].WeightBP = invBasisPoints(acc.Holdings[j].MarketValueMinor, acc.HoldingsValueMinor)
		}
	}

	overview := &investmentOverviewDTO{
		Accounts:     accounts,
		ByOwner:      []investmentOwnerDTO{},
		ByKind:       []investmentKindDTO{},
		ByAssetClass: []investmentAssetClassDTO{},
		TopHoldings:  []investmentTopHoldingDTO{},
	}
	ownerIndex := map[string]int{}
	kindIndex := map[string]int{}
	classIndex := map[string]int{}

	for _, acc := range accounts {
		overview.AccountCount++
		overview.HoldingCount += acc.HoldingCount
		overview.TotalCostMinor += acc.CostMinor
		overview.TotalHoldingsValueMinor += acc.HoldingsValueMinor
		overview.TotalCashMinor += acc.CashMinor
		overview.TotalUnrealizedPNLMinor += acc.UnrealizedPNLMinor
		overview.TotalDividendsMinor += acc.DividendsMinor

		ownerID := acc.OwnerMemberID
		ownerName := acc.OwnerName
		if ownerID == "" {
			ownerName = "未分配"
		}
		oi, ok := ownerIndex[ownerID]
		if !ok {
			ownerIndex[ownerID] = len(overview.ByOwner)
			overview.ByOwner = append(overview.ByOwner, investmentOwnerDTO{OwnerMemberID: ownerID, OwnerName: ownerName})
			oi = ownerIndex[ownerID]
		}
		ov := &overview.ByOwner[oi]
		ov.MarketValueMinor += acc.MarketValueMinor
		ov.CostMinor += acc.CostMinor
		ov.ReturnMinor += acc.ReturnMinor
		ov.DividendsMinor += acc.DividendsMinor
		ov.HoldingCount += acc.HoldingCount

		ki, ok := kindIndex[acc.Kind]
		if !ok {
			kindIndex[acc.Kind] = len(overview.ByKind)
			overview.ByKind = append(overview.ByKind, investmentKindDTO{Kind: acc.Kind, Label: investmentKindLabel(acc.Kind)})
			ki = kindIndex[acc.Kind]
		}
		kv := &overview.ByKind[ki]
		kv.MarketValueMinor += acc.MarketValueMinor
		kv.CostMinor += acc.CostMinor
		kv.ReturnMinor += acc.ReturnMinor
		kv.DividendsMinor += acc.DividendsMinor
		kv.HoldingCount += acc.HoldingCount

		for _, h := range acc.Holdings {
			key := h.AssetClass
			if key == "" {
				key = h.AssetLabel
			}
			ci, ok := classIndex[key]
			if !ok {
				classIndex[key] = len(overview.ByAssetClass)
				overview.ByAssetClass = append(overview.ByAssetClass, investmentAssetClassDTO{
					AssetClass: key, Label: h.AssetLabel,
				})
				ci = classIndex[key]
			}
			cv := &overview.ByAssetClass[ci]
			cv.MarketValueMinor += h.MarketValueMinor
			cv.CostMinor += h.CostMinor
			cv.ReturnMinor += h.TotalReturnMinor
			cv.DividendsMinor += h.DividendsMinor
			cv.HoldingCount++
		}
	}

	overview.TotalMarketValueMinor = overview.TotalHoldingsValueMinor + overview.TotalCashMinor
	overview.TotalReturnMinor = overview.TotalUnrealizedPNLMinor + overview.TotalDividendsMinor
	overview.TotalReturnBP = invBasisPoints(overview.TotalReturnMinor, overview.TotalCostMinor)
	overview.TotalDividendYieldBP = invBasisPoints(overview.TotalDividendsMinor, overview.TotalCostMinor)

	for i := range overview.ByOwner {
		v := &overview.ByOwner[i]
		v.ReturnBP = invBasisPoints(v.ReturnMinor, v.CostMinor)
		v.DividendYieldBP = invBasisPoints(v.DividendsMinor, v.CostMinor)
	}
	for i := range overview.ByKind {
		v := &overview.ByKind[i]
		v.ReturnBP = invBasisPoints(v.ReturnMinor, v.CostMinor)
		v.DividendYieldBP = invBasisPoints(v.DividendsMinor, v.CostMinor)
	}
	for i := range overview.ByAssetClass {
		v := &overview.ByAssetClass[i]
		v.ReturnBP = invBasisPoints(v.ReturnMinor, v.CostMinor)
		v.DividendYieldBP = invBasisPoints(v.DividendsMinor, v.CostMinor)
		v.WeightBP = invBasisPoints(v.MarketValueMinor, overview.TotalHoldingsValueMinor)
	}

	for _, acc := range accounts {
		for _, h := range acc.Holdings {
			overview.TopHoldings = append(overview.TopHoldings, investmentTopHoldingDTO{
				ID: h.ID, Symbol: h.Symbol, Name: h.Name, AccountID: acc.ID, AccountName: acc.Name,
				OwnerMemberID: acc.OwnerMemberID, OwnerName: acc.OwnerName,
				MarketValueMinor: h.MarketValueMinor, TotalReturnMinor: h.TotalReturnMinor,
				TotalReturnBP: h.TotalReturnBP, DividendYieldBP: h.DividendYieldBP,
			})
		}
	}
	sort.SliceStable(overview.TopHoldings, func(i, j int) bool {
		if overview.TopHoldings[i].TotalReturnMinor == overview.TopHoldings[j].TotalReturnMinor {
			return overview.TopHoldings[i].MarketValueMinor > overview.TopHoldings[j].MarketValueMinor
		}
		return overview.TopHoldings[i].TotalReturnMinor > overview.TopHoldings[j].TotalReturnMinor
	})
	if len(overview.TopHoldings) > 8 {
		overview.TopHoldings = overview.TopHoldings[:8]
	}

	reminders, err := a.DB.QueryContext(ctx, `SELECT d.id,d.account_id,d.holding_id,h.name,h.symbol,
		d.record_on,d.payable_on,d.expected_minor FROM investment_dividend_reminders d
		JOIN investment_holdings h ON h.household_id=d.household_id AND h.id=d.holding_id AND h.account_id=d.account_id
		JOIN investment_accounts a ON a.household_id=d.household_id AND a.id=d.account_id
		WHERE d.household_id=? AND d.record_on<=? AND d.resolution IS NULL AND a.status='active'
		ORDER BY d.payable_on,d.id`, householdID, a.businessDate())
	if err != nil {
		return nil, err
	}
	defer reminders.Close()
	for reminders.Next() {
		var reminder dividendReminder
		if err := reminders.Scan(&reminder.ID, &reminder.AccountID, &reminder.HoldingID, &reminder.Name,
			&reminder.Symbol, &reminder.RecordOn, &reminder.PayableOn, &reminder.ExpectedMinor); err != nil {
			return nil, err
		}
		overview.DividendReminders = append(overview.DividendReminders, reminder)
	}
	if err := reminders.Err(); err != nil {
		return nil, err
	}

	return overview, nil
}

const investmentPageSize = 5

func (o *investmentOverviewDTO) paginate(page int, order string, sizes ...int) {
	items := make([]investmentPageItem, 0, o.HoldingCount)
	for i := range o.Accounts {
		account := &o.Accounts[i]
		for _, holding := range account.Holdings {
			items = append(items, investmentPageItem{account.ID, holding})
			if account.Kind == "security" && holding.QuantityMicros > 0 {
				o.StockPositions = append(o.StockPositions, investmentStockPosition{
					Symbol: holding.Symbol, Name: holding.Name, QuantityMicros: holding.QuantityMicros, CostMinor: holding.CostMinor,
				})
			}
		}
		account.Holdings = []investmentHoldingDTO{}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Holding, items[j].Holding
		if order == "dividend_desc" {
			if (a.RecordedDividendYieldBP == nil) != (b.RecordedDividendYieldBP == nil) {
				return a.RecordedDividendYieldBP != nil
			}
			if a.RecordedDividendYieldBP != nil && *a.RecordedDividendYieldBP != *b.RecordedDividendYieldBP {
				return *a.RecordedDividendYieldBP > *b.RecordedDividendYieldBP
			}
		}
		if a.TotalReturnBP != b.TotalReturnBP {
			if order == "asc" {
				return a.TotalReturnBP < b.TotalReturnBP
			}
			return a.TotalReturnBP > b.TotalReturnBP
		}
		if a.TotalReturnMinor != b.TotalReturnMinor {
			return a.TotalReturnMinor > b.TotalReturnMinor
		}
		return a.ID < b.ID
	})
	size := investmentPageSize
	if len(sizes) > 0 {
		size = sizes[0]
	}
	page = min(page, max(1, (len(items)+size-1)/size))
	start := (page - 1) * size
	items = items[start:min(start+size, len(items))]
	o.PageItems, o.Page = &items, page
}
