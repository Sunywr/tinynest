-- Read PFM's scheduled dividend eligibility results; retain locally confirmed events.
INSERT INTO investment_dividend_reminders
    (household_id,id,account_id,holding_id,record_on,payable_on,expected_minor,resolution)
SELECT src.household_id,src.id,src.account_id,src.holding_id,
       src.record_on,src.payable_on,src.expected_minor,src.resolution
FROM (
    SELECT h.household_id,CONCAT('pfm-dividend-',d.id) AS id,
           h.account_id,h.id AS holding_id,DATE_FORMAT(d.record_date,'%Y-%m-%d') AS record_on,
           DATE_FORMAT(d.ex_dividend_date,'%Y-%m-%d') AS payable_on,
           ROUND(d.expected_pretax_amount*100) AS expected_minor,
           CASE WHEN d.matched_account_id IS NOT NULL THEN 'pfm_recorded' END AS resolution
    FROM pfm.stock_dividend_alert d
    JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=d.owner_id
    JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
    JOIN investment_holdings h ON h.household_id=b.household_id
      AND h.id=CONVERT(CONCAT('pfm-holding-',d.invest_id) USING utf8mb4) COLLATE utf8mb4_0900_bin
    JOIN investment_accounts a ON a.id=h.account_id AND a.household_id=h.household_id AND a.owner_member_id=b.local_id
    WHERE d.eligible_share>0 AND ROUND(d.expected_pretax_amount*100)>0
      AND (d.status='pending' OR d.matched_account_id IS NOT NULL)
) src
ON DUPLICATE KEY UPDATE
  expected_minor=IF(investment_dividend_reminders.resolution IS NULL,src.expected_minor,investment_dividend_reminders.expected_minor),
  resolution=COALESCE(investment_dividend_reminders.resolution,src.resolution);
