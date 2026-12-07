package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
)

const spendingDate = "2006-01-02"

type spendingPeriod struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func spendingPeriods(month, year string, today time.Time) (spendingPeriod, spendingPeriod, bool) {
	layout, value, months := "2006-01", month, 1
	if year != "" {
		if month != "" {
			return spendingPeriod{}, spendingPeriod{}, false
		}
		layout, value, months = "2006", year, 12
	}
	if value == "" {
		value = today.Format(layout)
	}
	start, err := time.Parse(layout, value)
	if err != nil || start.Year() < 2 || start.Format(spendingDate) > today.Format(spendingDate) {
		return spendingPeriod{}, spendingPeriod{}, false
	}
	prior := start.AddDate(-1, 0, 0)
	end := start.AddDate(0, months, -1).Format(spendingDate)
	priorEnd := prior.AddDate(0, months, -1).Format(spendingDate)
	if value == today.Format(layout) {
		end = today.Format(spendingDate)
		priorDate := time.Date(today.Year()-1, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
		if priorDate.Month() != today.Month() {
			priorDate = priorDate.AddDate(0, 0, -1)
		}
		priorEnd = priorDate.Format(spendingDate)
	}
	return spendingPeriod{start.Format(spendingDate), end}, spendingPeriod{prior.Format(spendingDate), priorEnd}, true
}

func defaultSpendingGroup(household, id, name string) string {
	switch strings.TrimSpace(name) {
	case "提前还贷", "提前还房贷", "房贷提前还款", "契税", "购房契税", "股票买卖", "理财买卖", "投资交易手续费":
		return "excluded"
	}
	code, seeded := strings.CutPrefix(id, "cat_"+household+"_")
	if !seeded {
		return "unassigned"
	}
	switch code {
	case "food", "transport", "living", "furniture", "work", "housing", "car":
		return "essential"
	case "snack", "clothing", "toys", "games", "fun", "travel":
		return "lifestyle"
	case "sport", "education":
		return "growth"
	case "parenting":
		return "family"
	default:
		return "unassigned"
	}
}

type spendingCategory struct {
	ID      string                `json:"id"`
	Name    string                `json:"name"`
	Group   string                `json:"group"`
	Current int64                 `json:"current_minor"`
	Prior   int64                 `json:"prior_minor"`
	Tags    []transactionTagCount `json:"tags,omitempty"`
}

func (a *API) handleSpendingStructure(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	current, prior, ok := spendingPeriods(r.URL.Query().Get("month"), r.URL.Query().Get("year"), a.businessToday())
	if !ok {
		writeErr(w, 400, "invalid_request", "请选择有效且已开始的月份或年份")
		return
	}
	// Resolve reversals to the original transaction so both sides use the same classification.
	rows, err := a.DB.QueryContext(r.Context(), `
 WITH eligible AS (
   SELECT SUBSTR(l.account_code, 6) AS category_id,
     CASE WHEN sp.transaction_id IS NULL THEN 0 ELSE 1 END AS placeholder,
     e.occurred_on, l.debit_minor-l.credit_minor AS amount_minor,
     CASE WHEN e.reversal_of IS NULL AND t.status='posted' THEN t.note END AS note,
     t.id AS transaction_id
   FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
   LEFT JOIN journal_entries original ON original.household_id=e.household_id AND original.id=e.reversal_of
   LEFT JOIN statement_placeholders sp ON sp.household_id=e.household_id
     AND sp.transaction_id=COALESCE(original.biz_id,e.biz_id)
     AND COALESCE(original.biz_type,e.biz_type)='expense'
   LEFT JOIN transactions t ON t.household_id=e.household_id
     AND t.id=COALESCE(original.biz_id,e.biz_id)
   WHERE e.household_id=? AND l.account_code LIKE ?
     AND (sp.transaction_id IS NOT NULL OR (
       COALESCE(original.biz_type,e.biz_type) <> ?
       AND COALESCE(t.note,'') NOT LIKE '%提前还贷%'
       AND COALESCE(t.note,'') NOT LIKE '%提前还房贷%'
       AND COALESCE(t.note,'') NOT LIKE '%房贷提前还款%'
       AND COALESCE(t.note,'') NOT LIKE '%契税%'
       AND COALESCE(t.note,'') NOT LIKE '%投资交易手续费%'
       AND NOT ((COALESCE(t.note,'') LIKE '%股票%' OR COALESCE(t.note,'') LIKE '%理财%')
         AND (COALESCE(t.note,'') LIKE '%买入%' OR COALESCE(t.note,'') LIKE '%卖出%'
           OR COALESCE(t.note,'') LIKE '%申购%' OR COALESCE(t.note,'') LIKE '%赎回%'))
     ))
     AND (e.occurred_on BETWEEN ? AND ? OR e.occurred_on BETWEEN ? AND ?)
 ), amounts AS (
   SELECT category_id, placeholder,
     SUM(CASE WHEN occurred_on BETWEEN ? AND ? THEN amount_minor ELSE 0 END) AS current_minor,
     SUM(CASE WHEN occurred_on BETWEEN ? AND ? THEN amount_minor ELSE 0 END) AS prior_minor
   FROM eligible GROUP BY category_id, placeholder
 )
 SELECT c.id,c.name,c.spending_group,0,COALESCE(m.current_minor,0),COALESCE(m.prior_minor,0),NULL,NULL
 FROM categories c LEFT JOIN amounts m ON m.category_id=c.id AND m.placeholder=0
 WHERE c.household_id=? AND c.kind='expense'
   AND (c.active>=0 OR COALESCE(m.current_minor,0)<>0 OR COALESCE(m.prior_minor,0)<>0)
 UNION ALL
 SELECT '', '', NULL, 1, COALESCE(SUM(current_minor),0), COALESCE(SUM(prior_minor),0),NULL,NULL
 FROM amounts WHERE placeholder=1
 UNION ALL
 SELECT DISTINCT category_id,'',NULL,2,0,0,note,transaction_id FROM eligible
 WHERE placeholder=0 AND (note LIKE '%#%' OR note LIKE '%＃%')
 ORDER BY 2,1`, p.HouseholdID, expenseAccountPattern, investmentFeeEntryType,
		current.From, current.To, prior.From, prior.To, current.From, current.To, prior.From, prior.To, p.HouseholdID)
	if err != nil {
		internalErr(w, err)
		return
	}
	defer rows.Close()
	items := []spendingCategory{}
	tagCounts := make(map[string]map[string]transactionTagCount)
	var currentPlaceholder, priorPlaceholder int64
	for rows.Next() {
		var item spendingCategory
		var override, note, transactionID sql.NullString
		var placeholder int
		if err := rows.Scan(&item.ID, &item.Name, &override, &placeholder, &item.Current, &item.Prior, &note, &transactionID); err != nil {
			internalErr(w, err)
			return
		}
		if placeholder == 2 {
			if tagCounts[item.ID] == nil {
				tagCounts[item.ID] = make(map[string]transactionTagCount)
			}
			countTransactionTags(tagCounts[item.ID], note.String, "")
			continue
		}
		if placeholder == 1 {
			currentPlaceholder, priorPlaceholder = item.Current, item.Prior
			continue
		}
		item.Group = defaultSpendingGroup(p.HouseholdID, item.ID, item.Name)
		if override.Valid {
			item.Group = override.String
		}
		if item.Group == "excluded" {
			item.Current, item.Prior = 0, 0
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		internalErr(w, err)
		return
	}
	for i := range items {
		if items[i].Group != "excluded" {
			items[i].Tags = sortedTransactionTags(tagCounts[items[i].ID])
		}
	}
	writeJSON(w, 200, map[string]any{"current": current, "prior": prior, "items": items,
		"current_placeholder_minor": currentPlaceholder, "prior_placeholder_minor": priorPlaceholder})
}

func (a *API) handleSpendingGroup(w http.ResponseWriter, r *http.Request) {
	p, _ := principal(r)
	var in struct {
		Group string `json:"group"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, 400, "invalid_request", "请提供消费分组")
		return
	}
	switch in.Group {
	case "essential", "lifestyle", "growth", "family", "unassigned", "excluded":
	default:
		writeErr(w, 400, "invalid_request", "消费分组无效")
		return
	}
	id := r.PathValue("id")
	result, err := a.DB.ExecContext(r.Context(),
		`UPDATE categories SET spending_group=? WHERE household_id=? AND id=? AND kind='expense'`, in.Group, p.HouseholdID, id)
	if err != nil {
		internalErr(w, err)
		return
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		var existing string
		err = a.DB.QueryRowContext(r.Context(), `SELECT id FROM categories WHERE household_id=? AND id=? AND kind='expense'`, p.HouseholdID, id).Scan(&existing)
	}
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, 404, "not_found", "支出分类不存在")
		return
	}
	if err != nil {
		internalErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"id": id, "group": in.Group})
}
