INSERT INTO investment_month_end (household_id,account_id,observed_on,total_minor)
WITH candidates AS (
  SELECT s.account_id,DATE(s.date) AS observed_on,s.total_asset,0 AS priority,s.id AS sequence_no
  FROM pfm.account_accountsnapshot s
  WHERE s.date <= DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR)
  UNION ALL
  SELECT sa.id,t.trade_date,t.total_asset,1,0
  FROM pfm.stock_account_daily_trend t
  JOIN pfm.account_stockaccount sa ON sa.owner_id=t.owner_key
  WHERE t.trade_date <= DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR)
    AND t.owner_key<>0
    AND NOT EXISTS (SELECT 1 FROM pfm.account_stockaccount other WHERE other.owner_id=sa.owner_id AND other.id<>sa.id)
), ranked AS (
  SELECT account_id,observed_on,total_asset,
         ROW_NUMBER() OVER (PARTITION BY account_id,observed_on ORDER BY priority DESC,sequence_no DESC) AS rank_in_day
  FROM candidates
)
SELECT b.household_id,a.id,DATE_FORMAT(r.observed_on,'%Y-%m-%d'),CAST(ROUND(r.total_asset*100) AS SIGNED)
FROM ranked r
JOIN pfm.account_stockaccount sa ON sa.id=r.account_id
JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=sa.owner_id
JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
JOIN investment_accounts a ON a.household_id=b.household_id AND a.owner_member_id=b.local_id
 AND a.id=CONVERT(CONCAT('pfm-security-',r.account_id) USING utf8mb4) COLLATE utf8mb4_0900_bin
WHERE r.rank_in_day=1;
