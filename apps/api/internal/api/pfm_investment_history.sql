INSERT INTO investment_history (household_id,source_id,account_id,occurred_on,kind,amount_minor,note,wealth_holding_id,source_action)
SELECT b.household_id,t.id,a.id,DATE_FORMAT(t.account_date,'%Y-%m-%d'),
       CASE WHEN c.name='stock_account' THEN 'transfer'
            WHEN a.kind='wealth' THEN 'wealth' ELSE 'security' END,
       CAST(ROUND((COALESCE(t.income,0)-COALESCE(t.expenditure,0))*100) AS SIGNED),
       CONCAT_WS(' · ',NULLIF(t.description,''),NULLIF(t.remark,'')),
       CASE WHEN a.kind='wealth' AND i.invest_type_id<>1 THEN CONCAT('pfm-holding-',i.id) END,
       CASE
         WHEN i.id IS NULL OR a.kind<>'wealth' THEN NULL
         WHEN t.description LIKE '%手续费%' OR tags.action_rank=1 THEN 'fee'
         WHEN t.description LIKE '%清仓%' OR t.description LIKE '%全部赎回%' OR tags.action_rank=2 THEN 'close'
         WHEN t.description LIKE '%建仓%' OR tags.action_rank=3 THEN 'open'
         WHEN t.description LIKE '%加仓%' OR tags.action_rank=4 THEN 'buy'
         WHEN t.description LIKE '%减仓%' OR t.description LIKE '%赎回%' OR t.description LIKE '%卖出%' OR tags.action_rank=5 THEN 'sell'
       END
FROM pfm.account_account t
JOIN pfm.account_category c ON c.id=t.account_type_id
JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=t.owner_id_id
JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
LEFT JOIN pfm.account_invest i ON i.id=t.invest_id AND i.owner_id_id=t.owner_id_id
JOIN investment_accounts a ON a.household_id=b.household_id AND a.owner_member_id=b.local_id
 AND a.id=CONVERT(CASE
     WHEN c.name='financial' AND t.stock_account_id IS NULL THEN CONCAT('pfm-wealth-',b.pfm_id)
     WHEN t.stock_account_id IS NOT NULL THEN CONCAT('pfm-security-',t.stock_account_id)
     WHEN c.name IN ('stock','stock_account') OR i.invest_type_id=1 THEN
       (SELECT CONCAT('pfm-security-',MIN(s.id)) FROM pfm.account_stockaccount s
        WHERE s.owner_id=b.pfm_id HAVING COUNT(*)=1)
     WHEN i.id IS NOT NULL THEN CONCAT('pfm-wealth-',b.pfm_id)
 END USING utf8mb4) COLLATE utf8mb4_0900_bin
LEFT JOIN LATERAL (
  SELECT MIN(CASE
    WHEN label.name LIKE '%手续费%' THEN 1
    WHEN label.name IN ('清仓','全部赎回') THEN 2
    WHEN label.name='建仓' THEN 3
    WHEN label.name='加仓' THEN 4
    WHEN label.name IN ('减仓','赎回','卖出') THEN 5
  END) AS action_rank
  FROM pfm.account_accountlabel link
  JOIN pfm.account_label label ON label.id=link.label_id_id
  WHERE link.account_id_id=t.id AND a.kind='wealth' AND i.id IS NOT NULL
) tags ON TRUE
WHERE (c.name IN ('stock','financial','stock_account') OR i.id IS NOT NULL)
  AND t.historical_parent_id IS NULL
  AND ROUND((COALESCE(t.income,0)-COALESCE(t.expenditure,0))*100)<>0;
