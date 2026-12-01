INSERT INTO investment_wealth_values (household_id,account_id,product_id,observed_on,net_value_minor)
WITH products AS (
 SELECT a.household_id,a.id AS account_id,i.id,i.owner_id_id,i.code,i.status,i.value,
        DATE(i.create_at) AS created_on
 FROM investment_accounts a
 JOIN pfm_sync_bindings b ON b.household_id=a.household_id AND b.kind='member' AND b.local_id=a.owner_member_id
 JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
 JOIN pfm.account_invest i ON i.owner_id_id=b.pfm_id AND i.invest_type_id<>1
 WHERE a.kind='wealth' AND a.source_ref=CONVERT(CONCAT('pfm-wealth-',b.pfm_id) USING utf8mb4) COLLATE utf8mb4_0900_bin
), trades AS (
 SELECT p.id,DATE(t.account_date) AS day,
   SUM(COALESCE(t.income,0)-COALESCE(t.expenditure,0)) AS cash,
   SUM(CASE
     WHEN COALESCE(t.expenditure,0)>0 THEN ABS(COALESCE(t.trade_share,0))
     WHEN COALESCE(t.income,0)>0 THEN -ABS(COALESCE(t.trade_share,0))
     ELSE 0 END) AS units,
   SUM(CASE WHEN COALESCE(t.trade_share,0)=0 AND
        COALESCE(t.income,0)<>COALESCE(t.expenditure,0) THEN 1 ELSE 0 END) AS unknown
 FROM products p JOIN pfm.account_account t ON t.invest_id=p.id AND t.owner_id_id=p.owner_id_id
 WHERE t.historical_parent_id IS NULL
 GROUP BY p.id,DATE(t.account_date)
), bounds AS (
 SELECT id,MIN(day) AS first_on,MAX(day) AS last_on,
        SUM(CASE WHEN cash<0 THEN 1 ELSE 0 END) AS purchases
 FROM trades GROUP BY id
), dates AS (
 SELECT p.id,DATE(n.date) AS day FROM products p JOIN pfm.account_dailynetvalue n ON n.code=p.code
 WHERE n.nav>0 AND n.date>=p.created_on
 UNION
 SELECT p.id,t.day FROM products p JOIN trades t ON t.id=p.id
 UNION
 SELECT p.id,COALESCE(DATE_SUB(COALESCE(b.first_on,p.created_on),INTERVAL 1 DAY),DATE('1900-01-01'))
 FROM products p LEFT JOIN bounds b ON b.id=p.id
 UNION
 SELECT id,DATE(UTC_TIMESTAMP()+INTERVAL 8 HOUR) FROM products
), marks AS (
 SELECT p.household_id,p.account_id,p.id,d.day,
 CASE
   WHEN d.day<COALESCE(b.first_on,p.created_on) THEN 0
   WHEN p.status=1 AND b.purchases>0 AND d.day>=b.last_on THEN 0
   WHEN p.status=0 AND d.day=DATE(UTC_TIMESTAMP()+INTERVAL 8 HOUR) AND b.purchases>0 THEN p.value
   WHEN COALESCE(SUM(t.unknown),0)=0 AND SUM(t.units)>=0 THEN
     SUM(t.units)*(SELECT n.nav FROM pfm.account_dailynetvalue n WHERE n.code=p.code
       AND n.date<=d.day AND n.nav>0 ORDER BY n.date DESC LIMIT 1)
 END + COALESCE(SUM(t.cash),0) AS net_value
 FROM dates d JOIN products p ON p.id=d.id
 LEFT JOIN bounds b ON b.id=p.id
 LEFT JOIN trades t ON t.id=p.id AND t.day<=d.day
 WHERE d.day<=DATE(UTC_TIMESTAMP()+INTERVAL 8 HOUR)
 GROUP BY p.household_id,p.account_id,d.day,p.id,p.status,p.value,p.created_on,p.code,b.first_on,b.last_on,b.purchases
)
SELECT household_id,account_id,id,DATE_FORMAT(day,'%Y-%m-%d'),CAST(ROUND(net_value*100) AS SIGNED)
FROM marks;
