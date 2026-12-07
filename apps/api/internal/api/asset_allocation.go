package api

import "context"

type closedAllocationHolding struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	AccountName string `json:"account_name"`
	AssetClass  string `json:"asset_class"`
	AssetLabel  string `json:"asset_label"`
}

func (a *API) closedAllocationHoldings(ctx context.Context, householdID string) ([]closedAllocationHolding, error) {
	rows, err := a.DB.QueryContext(ctx, `
		SELECT h.id, h.name, COALESCE(ia.display_name, ia.name), h.asset_class, h.asset_label
		FROM investment_holdings h
		JOIN investment_accounts ia ON ia.id=h.account_id AND ia.household_id=h.household_id
		WHERE h.household_id=? AND h.status='closed' AND ia.status<>'deleted'
		ORDER BY h.name, h.id`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []closedAllocationHolding{}
	for rows.Next() {
		var item closedAllocationHolding
		if err := rows.Scan(&item.ID, &item.Name, &item.AccountName, &item.AssetClass, &item.AssetLabel); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
