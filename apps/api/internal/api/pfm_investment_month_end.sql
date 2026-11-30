INSERT INTO investment_month_end (household_id,account_id,observed_on,total_minor)
SELECT b.household_id,a.id,DATE_FORMAT(r.date,'%Y-%m-%d'),CAST(ROUND(r.total_asset*100) AS SIGNED)
FROM (
  SELECT s.account_id,s.date,s.total_asset,
         ROW_NUMBER() OVER (PARTITION BY s.account_id,YEAR(s.date),MONTH(s.date) ORDER BY s.date DESC,s.id DESC) AS rank_in_month
  FROM pfm.account_accountsnapshot s
  WHERE s.date >= DATE_SUB(DATE_FORMAT(UTC_TIMESTAMP() + INTERVAL 8 HOUR,'%Y-%m-01'),INTERVAL 12 MONTH)
    AND s.date <= DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR)
) r
JOIN pfm.account_stockaccount sa ON sa.id=r.account_id
JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=sa.owner_id
JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
JOIN investment_accounts a ON a.household_id=b.household_id AND a.owner_member_id=b.local_id
 AND a.id=CONVERT(CONCAT('pfm-security-',r.account_id) USING utf8mb4) COLLATE utf8mb4_0900_bin
WHERE r.rank_in_month=1;
