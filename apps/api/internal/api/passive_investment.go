package api

import "context"

type passiveInvestment struct {
	Profit    int64 `json:"profit_minor"`
	Covered   int   `json:"covered"`
	Total     int   `json:"total"`
	Partial   int   `json:"partial"`
	Estimated int   `json:"estimated"`
}

func (a *API) passiveInvestment(ctx context.Context, household, from, to, today string) (passiveInvestment, error) {
	var result passiveInvestment
	to = min(to, today)
	if from > to {
		return result, nil
	}
	err := a.DB.QueryRowContext(ctx, `
 SELECT COUNT(*),
 COUNT(CASE WHEN q.through_on IS NOT NULL OR e.observed_on>=? AND e.observed_on>b.observed_on THEN b.observed_on END),
 COUNT(CASE WHEN q.through_on IS NULL AND b.observed_on>=? AND e.observed_on>b.observed_on THEN b.observed_on END),
 COUNT(q.through_on),
 COALESCE(SUM(CASE WHEN q.through_on IS NOT NULL THEN q.profit_minor+e.total_minor-q.closing_minor+COALESCE((
   SELECT SUM(h.amount_minor) FROM investment_history h
   WHERE h.household_id=a.household_id AND h.account_id=a.id AND h.kind='transfer'
     AND h.occurred_on>q.through_on AND h.occurred_on<=e.observed_on
 ),0) WHEN e.observed_on>=? AND e.observed_on>b.observed_on THEN e.total_minor-b.total_minor+COALESCE((
   SELECT SUM(h.amount_minor) FROM investment_history h
   WHERE h.household_id=a.household_id AND h.account_id=a.id
     AND h.kind='transfer'
     AND h.occurred_on>b.observed_on AND h.occurred_on<=e.observed_on
 ),0) END),0)
 FROM investment_accounts a
 LEFT JOIN investment_month_end b ON b.household_id=a.household_id AND b.account_id=a.id
 AND b.observed_on=COALESCE((
   SELECT MAX(v.observed_on) FROM investment_month_end v
   WHERE v.household_id=a.household_id AND v.account_id=a.id AND v.observed_on<?
 ),(
   SELECT MIN(v.observed_on) FROM investment_month_end v
   WHERE v.household_id=a.household_id AND v.account_id=a.id AND v.observed_on BETWEEN ? AND ?
 ))
 LEFT JOIN investment_month_end e ON e.household_id=a.household_id AND e.account_id=a.id
 AND e.observed_on=(SELECT MAX(v.observed_on) FROM investment_month_end v WHERE v.household_id=a.household_id AND v.account_id=a.id AND v.observed_on<=?)
 AND NOT EXISTS (
   SELECT 1 FROM investment_history h
   WHERE h.household_id=a.household_id AND h.account_id=a.id AND h.kind='transfer'
     AND ((h.occurred_on>b.observed_on AND h.occurred_on<?)
       OR (h.occurred_on>e.observed_on AND h.occurred_on<=?))
 )
 LEFT JOIN investment_return_estimates q ON q.household_id=a.household_id AND q.account_id=a.id
   AND q.from_on=? AND q.through_on<=e.observed_on
 WHERE a.household_id=? AND a.status<>'deleted'
 AND a.source_ref LIKE 'pfm-security-%'`, from, from, from, from, from, to, to, from, to, from, household).
		Scan(&result.Total, &result.Covered, &result.Partial, &result.Estimated, &result.Profit)
	if err != nil {
		return result, err
	}
	var wealth passiveInvestment
	err = a.DB.QueryRowContext(ctx, `
 SELECT COUNT(*), COUNT(closing.net_value_minor-CASE WHEN start_on IS NULL THEN 0 ELSE opening.net_value_minor END),
 COALESCE(SUM(closing.net_value_minor-CASE WHEN start_on IS NULL THEN 0 ELSE opening.net_value_minor END),0)
 FROM (
   SELECT v.account_id,v.product_id,
      MAX(CASE WHEN v.observed_on<? THEN v.observed_on END) AS start_on,
      MAX(CASE WHEN v.observed_on<=? THEN v.observed_on END) AS end_on
   FROM investment_wealth_values v JOIN investment_accounts a
     ON a.household_id=v.household_id AND a.id=v.account_id
   WHERE v.household_id=? AND a.status<>'deleted'
   GROUP BY v.account_id,v.product_id
 ) p
 LEFT JOIN investment_wealth_values opening
   ON opening.household_id=? AND opening.account_id=p.account_id AND opening.product_id=p.product_id AND opening.observed_on=p.start_on
 LEFT JOIN investment_wealth_values closing
   ON closing.household_id=? AND closing.account_id=p.account_id AND closing.product_id=p.product_id AND closing.observed_on=p.end_on
 WHERE end_on IS NOT NULL`, from, to, household, household, household).
		Scan(&wealth.Total, &wealth.Covered, &wealth.Profit)
	result.Profit += wealth.Profit
	result.Total += wealth.Total
	result.Covered += wealth.Covered
	if err != nil {
		return result, err
	}
	// Local lots without a historical market value can still be valued when
	// the opening balance is zero and the closing balance is zero or current.
	var local passiveInvestment
	err = a.DB.QueryRowContext(ctx, `
 SELECT COUNT(*),COUNT(profit),COALESCE(SUM(profit),0) FROM (
  SELECT CASE WHEN
    (opening.quantity_micros=0 OR (opening.id IS NULL AND first_op.action='open'))
    AND (closing.quantity_micros=0 OR (closing.id=latest.id AND ?=?))
  THEN COALESCE((SELECT SUM(o.cash_minor) FROM investment_operations o
    WHERE o.household_id=h.household_id AND o.holding_id=h.id AND o.occurred_on BETWEEN ? AND ?),0)
    + CASE WHEN closing.quantity_micros=0 THEN 0 ELSE h.market_value_minor END END AS profit
  FROM investment_holdings h JOIN investment_accounts a ON a.id=h.account_id AND a.household_id=h.household_id
  JOIN investment_operations first_op ON first_op.household_id=h.household_id AND first_op.holding_id=h.id AND first_op.sequence_no=1
  JOIN investment_operations latest ON latest.household_id=h.household_id AND latest.holding_id=h.id
    AND latest.sequence_no=(SELECT MAX(o.sequence_no) FROM investment_operations o WHERE o.household_id=h.household_id AND o.holding_id=h.id)
  LEFT JOIN investment_operations opening ON opening.household_id=h.household_id AND opening.holding_id=h.id
    AND opening.sequence_no=(SELECT MAX(o.sequence_no) FROM investment_operations o WHERE o.household_id=h.household_id AND o.holding_id=h.id AND o.occurred_on<?)
  JOIN investment_operations closing ON closing.household_id=h.household_id AND closing.holding_id=h.id
    AND closing.sequence_no=(SELECT MAX(o.sequence_no) FROM investment_operations o WHERE o.household_id=h.household_id AND o.holding_id=h.id AND o.occurred_on<=?)
  WHERE h.household_id=? AND h.source_ref IS NULL AND a.status<>'deleted'
    AND (a.source_ref IS NULL OR a.source_ref NOT LIKE 'pfm-security-%')
 ) lots`, to, today, from, to, from, to, household).Scan(&local.Total, &local.Covered, &local.Profit)
	result.Profit += local.Profit
	result.Total += local.Total
	result.Covered += local.Covered
	return result, err
}
