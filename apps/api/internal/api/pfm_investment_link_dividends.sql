UPDATE investment_history history
JOIN pfm.stock_dividend_alert event ON event.matched_account_id=history.source_id
JOIN investment_holdings holding ON holding.household_id=history.household_id
 AND holding.account_id=history.account_id
 AND holding.id=CONVERT(CONCAT('pfm-holding-',event.invest_id) USING utf8mb4) COLLATE utf8mb4_0900_bin
JOIN investment_dividend_reminders reminder ON reminder.household_id=holding.household_id
 AND reminder.id=CONVERT(CONCAT('pfm-dividend-',event.id) USING utf8mb4) COLLATE utf8mb4_0900_bin
 AND reminder.holding_id=holding.id AND reminder.resolution='pfm_recorded'
SET history.dividend_holding_id=holding.id
WHERE history.kind='security' AND history.amount_minor>0;
