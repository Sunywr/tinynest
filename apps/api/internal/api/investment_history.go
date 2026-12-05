package api

import (
	"context"
	"database/sql"
	_ "embed"
	"sort"
	"time"
)

//go:embed pfm_investment_history.sql
var pfmInvestmentHistorySQL string

//go:embed pfm_investment_month_end.sql
var pfmInvestmentMonthEndSQL string

//go:embed pfm_investment_wealth_daily.sql
var pfmInvestmentWealthDailySQL string

//go:embed pfm_investment_link_dividends.sql
var pfmInvestmentLinkDividendsSQL string

// RefreshPFMInvestments refreshes the imported investment history without
// replaying trades into an already imported balance or the household ledger.
func (a *API) RefreshPFMInvestments(ctx context.Context) error {
	return a.DB.WithTx(ctx, func(tx *sql.Tx) error {
		for _, statement := range []string{
			`DELETE h FROM investment_history h JOIN pfm_sync_households s ON s.household_id=h.household_id AND s.enabled=1`,
			pfmInvestmentHistorySQL,
			`DELETE m FROM investment_month_end m JOIN pfm_sync_households s ON s.household_id=m.household_id AND s.enabled=1`,
			pfmInvestmentMonthEndSQL,
			`DELETE v FROM investment_wealth_values v JOIN pfm_sync_households s ON s.household_id=v.household_id AND s.enabled=1`,
			pfmInvestmentWealthDailySQL,
			pfmDividendRemindersSQL,
			pfmInvestmentLinkDividendsSQL,
		} {
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	})
}

type investmentHistoryItem struct {
	ID      int64  `json:"id"`
	Account string `json:"account"`
	On      string `json:"on"`
	Kind    string `json:"kind"`
	Amount  int64  `json:"amount_minor"`
	Note    string `json:"note"`
}

type investmentMonth struct {
	Month    string `json:"month"`
	AsOf     string `json:"as_of"`
	Profit   int64  `json:"profit_minor"`
	Covered  int    `json:"covered_accounts"`
	Accounts int    `json:"accounts"`
}

type investmentValuation struct {
	On    string
	Total int64
}

func (a *API) investmentHistory(ctx context.Context, householdID string, page int, overview *investmentOverviewDTO, sizes ...int) error {
	size := 20
	if len(sizes) > 0 {
		size = sizes[0]
	}
	const history = `WITH history AS (
		SELECT h.source_id AS id,COALESCE(a.display_name,a.name) AS name,h.occurred_on,
			CASE WHEN h.dividend_holding_id IS NOT NULL THEN 'dividend' ELSE h.kind END AS kind,
			h.amount_minor,h.note
		FROM investment_history h JOIN investment_accounts a ON a.id=h.account_id AND a.household_id=h.household_id
		LEFT JOIN investment_history_corrections c ON c.household_id=h.household_id AND c.source_id=h.source_id
		WHERE h.household_id=? AND COALESCE(c.deleted,0)=0
		UNION ALL
		SELECT -l.id,COALESCE(a.display_name,a.name),e.occurred_on,'transfer',l.credit_minor-l.debit_minor,l.memo
		FROM investment_accounts a JOIN journal_lines l ON l.account_code=CONCAT('1020:',a.id)
		JOIN journal_entries e ON e.id=l.entry_id AND e.household_id=a.household_id
		WHERE a.household_id=? AND e.biz_type='investment_transfer'
	) `
	var count int
	if err := a.DB.QueryRowContext(ctx, history+`SELECT COUNT(*) FROM history`, householdID, householdID).Scan(&count); err != nil {
		return err
	}
	page = min(page, max(1, (count+size-1)/size))
	rows, err := a.DB.QueryContext(ctx, history+`SELECT id,name,occurred_on,kind,amount_minor,note
		FROM history ORDER BY occurred_on DESC,CASE WHEN id<0 THEN 0 ELSE 1 END,ABS(id) DESC LIMIT ? OFFSET ?`,
		householdID, householdID, size, (page-1)*size)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []investmentHistoryItem{}
	for rows.Next() {
		var item investmentHistoryItem
		if err := rows.Scan(&item.ID, &item.Account, &item.On, &item.Kind, &item.Amount, &item.Note); err != nil {
			return err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	overview.History = &items
	overview.HistoryPage = page
	overview.HistoryPages = max(1, (count+size-1)/size)
	return nil
}

func (a *API) investmentMonthly(ctx context.Context, householdID string) ([]investmentMonth, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT a.id,m.observed_on,m.total_minor
		FROM investment_accounts a
		LEFT JOIN investment_month_end m ON m.household_id=a.household_id AND m.account_id=a.id
		WHERE a.household_id=? AND a.kind='security' AND a.status<>'deleted' AND a.source_ref LIKE 'pfm-security-%'
		ORDER BY m.observed_on`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := map[string]map[string]investmentValuation{}
	for rows.Next() {
		var account string
		var on sql.NullString
		var total sql.NullInt64
		if err := rows.Scan(&account, &on, &total); err != nil {
			return nil, err
		}
		if accounts[account] == nil {
			accounts[account] = map[string]investmentValuation{}
		}
		if on.Valid && len(on.String) == 10 {
			accounts[account][on.String[:7]] = investmentValuation{on.String, total.Int64}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	transfers, err := a.DB.QueryContext(ctx, `SELECT account_id,occurred_on,SUM(amount_minor)
		FROM investment_history WHERE household_id=? AND kind='transfer' GROUP BY account_id,occurred_on`, householdID)
	if err != nil {
		return nil, err
	}
	defer transfers.Close()
	cash := map[string][]investmentValuation{}
	for transfers.Next() {
		var account string
		var transfer investmentValuation
		if err := transfers.Scan(&account, &transfer.On, &transfer.Total); err != nil {
			return nil, err
		}
		cash[account] = append(cash[account], transfer)
	}
	if err = transfers.Err(); err != nil {
		return nil, err
	}
	return adjacentInvestmentMonths(accounts, cash), nil
}

func adjacentInvestmentMonths(accounts map[string]map[string]investmentValuation, cash map[string][]investmentValuation) []investmentMonth {
	months := map[string]investmentMonth{}

	for account, valuations := range accounts {
		for month, closing := range valuations {
			date, err := time.Parse("2006-01", month)
			if err != nil {
				continue
			}
			opening, ok := valuations[date.AddDate(0, -1, 0).Format("2006-01")]
			if !ok {
				continue
			}
			value := months[month]
			value.Month = month
			if value.AsOf == "" || value.AsOf > closing.On {
				value.AsOf = closing.On
			}
			value.Profit += closing.Total - opening.Total
			for _, transfer := range cash[account] {
				if transfer.On > opening.On && transfer.On <= closing.On {
					// Imported amounts are from the bank perspective.
					value.Profit += transfer.Total
				}
			}
			value.Covered++
			value.Accounts = len(accounts)
			months[month] = value
		}
	}
	result := []investmentMonth{}
	for _, value := range months {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Month > result[j].Month })
	return result
}
