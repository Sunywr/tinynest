-- Import the current PFM mortgage position and exact remaining installments.
-- Existing TinyNest records are preserved. Defaults to rollback.
START TRANSACTION;
SET @property_as_of := DATE(UTC_TIMESTAMP() + INTERVAL 8 HOUR);

INSERT INTO properties(household_id,id,payload)
WITH
future_rows AS (
  SELECT r.*,
         ROW_NUMBER() OVER (PARTITION BY r.loan_id ORDER BY r.due_date,r.period_no) AS row_no,
         COUNT(*) OVER (PARTITION BY r.loan_id) AS terms,
         LAST_VALUE(r.closing_principal) OVER (PARTITION BY r.loan_id ORDER BY r.due_date,r.period_no
           ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS final_principal,
         JSON_ARRAYAGG(JSON_OBJECT('on',DATE_FORMAT(r.due_date,'%Y-%m-%d'),
                   'principal_minor',CAST(ROUND(r.principal_due*100) AS SIGNED),
                   'interest_minor',CAST(ROUND(r.interest_due*100) AS SIGNED),
                   'remaining_minor',CAST(ROUND(r.closing_principal*100) AS SIGNED)))
           OVER (PARTITION BY r.loan_id ORDER BY r.due_date,r.period_no
                 ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS installments
  FROM pfm.mortgage_repayment_plan r
  WHERE r.status IN ('pending','partial') AND r.due_date >= @property_as_of
),
loan_payloads AS (
  SELECT l.property_id,
         ROW_NUMBER() OVER (PARTITION BY l.property_id ORDER BY l.id) AS row_no,
         JSON_ARRAYAGG(JSON_OBJECT('name',l.name,
             'principal_minor',CAST(ROUND(r.opening_principal*100) AS SIGNED),
             'rate_bp',CAST(ROUND(r.annual_rate*10000) AS SIGNED),
             'months',r.terms,'first_due',DATE_FORMAT(r.due_date,'%Y-%m-%d'),
             'method',l.repayment_method,'imported_plan',r.installments))
           OVER (PARTITION BY l.property_id ORDER BY l.id
                 ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS loans
  FROM pfm.mortgage_loan l
  JOIN future_rows r ON r.loan_id=l.id AND r.row_no=1
  WHERE l.enabled=1 AND r.terms BETWEEN 1 AND 480 AND r.final_principal=0
    AND l.repayment_method IN ('equal_payment','equal_principal')
),
fund_payloads AS (
  SELECT rule.property_id,
         ROW_NUMBER() OVER (PARTITION BY rule.property_id ORDER BY rule.priority,rule.id) AS row_no,
         JSON_ARRAYAGG(JSON_OBJECT('name',f.display_name,
             'balance_minor',CAST(ROUND((f.balance + COALESCE((SELECT SUM(CASE WHEN e.direction='income' THEN e.amount ELSE -e.amount END) FROM pfm.mortgage_housing_fund_ledger e WHERE e.fund_account_id=f.id AND e.entry_date<=@property_as_of),0))*100) AS SIGNED),
             'monthly_minor',CAST(ROUND(f.monthly_contribution*100) AS SIGNED),
             'deposit_day',f.contribution_day))
           OVER (PARTITION BY rule.property_id ORDER BY rule.priority,rule.id
                 ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING) AS funds
  FROM pfm.mortgage_fund_offset_rule rule
  JOIN pfm.mortgage_housing_fund_account f ON f.id=rule.fund_account_id AND f.enabled=1
  WHERE rule.enabled=1
)
SELECT DISTINCT b.household_id,CONCAT('pfm-property-',p.id),
       JSON_OBJECT('name',p.name,'address',COALESCE(p.address,''),'fund_as_of',DATE_FORMAT(@property_as_of,'%Y-%m-%d'),
                   'funds',COALESCE(f.funds,JSON_ARRAY()),'loans',COALESCE(l.loans,JSON_ARRAY()))
FROM pfm.mortgage_property p
JOIN pfm_sync_bindings b ON b.kind='member' AND b.pfm_id=p.owner_id
JOIN pfm_sync_households sh ON sh.household_id=b.household_id AND sh.enabled=1
LEFT JOIN fund_payloads f ON f.property_id=p.id AND f.row_no=1
LEFT JOIN loan_payloads l ON l.property_id=p.id AND l.row_no=1
WHERE p.enabled=1 AND NOT EXISTS (
  SELECT 1 FROM properties existing WHERE existing.household_id=b.household_id
   AND existing.id=CONVERT(CONCAT('pfm-property-',p.id) USING utf8mb4) COLLATE utf8mb4_0900_bin
)
AND NOT EXISTS (
  SELECT 1 FROM pfm.mortgage_loan source_loan
  LEFT JOIN future_rows r ON r.loan_id=source_loan.id AND r.row_no=1
  WHERE source_loan.property_id=p.id AND source_loan.enabled=1 AND source_loan.remaining_principal>0
    AND (r.id IS NULL OR r.terms NOT BETWEEN 1 AND 480 OR r.final_principal<>0
         OR source_loan.repayment_method NOT IN ('equal_payment','equal_principal'))
);

SELECT ROW_COUNT() AS imported_properties;
SELECT COUNT(*) AS properties,COALESCE(SUM(JSON_LENGTH(payload,'$.loans')),0) AS loans,
       COALESCE(SUM(JSON_LENGTH(payload,'$.funds')),0) AS fund_accounts,
       COALESCE(SUM(JSON_LENGTH(payload,'$.loans[0].imported_plan')+JSON_LENGTH(payload,'$.loans[1].imported_plan')),0) AS installments
FROM properties WHERE id LIKE 'pfm-property-%';
SET @finish := IF(COALESCE(@pfm_apply,0)=1,'COMMIT','ROLLBACK');
PREPARE property_finish FROM @finish;
EXECUTE property_finish;
DEALLOCATE PREPARE property_finish;
