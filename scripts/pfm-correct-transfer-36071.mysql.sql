-- Repair the user-confirmed internal transfer PFM 36071.
-- Rehearse by default. Set @pfm_apply=1 in the same MySQL session to commit.
START TRANSACTION;
SET @source_id = NULL;
SELECT t.id, t.household_id, a.ledger_code, clearing.id, clearing.ledger_code
INTO @source_id, @household, @cash_code, @clearing_id, @clearing_code
FROM transactions t
JOIN categories c ON c.id=t.category_id AND c.household_id=t.household_id
JOIN accounts a ON a.id=t.account_id AND a.household_id=t.household_id
JOIN accounts clearing ON clearing.id=CONCAT('pfm-family-clearing-',t.household_id)
  AND clearing.household_id=t.household_id AND clearing.kind='cash' AND clearing.status='disabled'
JOIN journal_entries e ON e.id=t.entry_id AND e.household_id=t.household_id
WHERE t.id='pfm-tx-36071' AND t.type='expense' AND t.status='posted'
  AND t.account_id='pfm-cash-9' AND a.kind='cash' AND t.to_account_id IS NULL
  AND t.occurred_on='2026-11-16' AND t.amount_minor=1000000 AND c.name='家人支持'
  AND e.status='posted' AND e.reversal_of IS NULL
FOR UPDATE;

INSERT INTO journal_entries(id,household_id,biz_type,biz_id,occurred_on,currency,reversal_of,created_by)
SELECT 'pfm-family-reversal-36071',household_id,'reversal',id,occurred_on,currency,entry_id,created_by
FROM transactions WHERE id=@source_id AND household_id=@household;

INSERT INTO journal_lines(entry_id,line_no,account_code,debit_minor,credit_minor)
SELECT 'pfm-family-reversal-36071',l.line_no,l.account_code,l.credit_minor,l.debit_minor
FROM transactions t JOIN journal_lines l ON l.entry_id=t.entry_id
WHERE t.id=@source_id AND t.household_id=@household;

INSERT INTO journal_entries(id,household_id,biz_type,biz_id,occurred_on,currency,created_by)
SELECT 'pfm-family-entry-36071',household_id,'transfer','pfm-family-transfer-36071',occurred_on,currency,created_by
FROM transactions WHERE id=@source_id AND household_id=@household;

INSERT INTO journal_lines(entry_id,line_no,account_code,debit_minor,credit_minor)
SELECT 'pfm-family-entry-36071',1,@clearing_code,amount_minor,0
FROM transactions WHERE id=@source_id AND household_id=@household
UNION ALL
SELECT 'pfm-family-entry-36071',2,@cash_code,0,amount_minor
FROM transactions WHERE id=@source_id AND household_id=@household;

INSERT INTO transactions(id,household_id,type,amount_minor,currency,occurred_on,account_id,to_account_id,member_id,note,entry_id,created_by)
SELECT 'pfm-family-transfer-36071',household_id,'transfer',amount_minor,currency,occurred_on,account_id,
       @clearing_id,member_id,note,'pfm-family-entry-36071',created_by
FROM transactions WHERE id=@source_id AND household_id=@household;

INSERT INTO transaction_source_metadata(transaction_id,source_id,item_key,kind,value)
SELECT 'pfm-family-transfer-36071',m.source_id,m.item_key,m.kind,m.value
FROM transaction_source_metadata m
JOIN transactions t ON t.id=m.transaction_id AND t.household_id=@household
WHERE t.id=@source_id;

UPDATE journal_entries e JOIN transactions t ON t.entry_id=e.id AND t.household_id=e.household_id
SET e.status='reversed' WHERE t.id=@source_id AND t.household_id=@household;
UPDATE transactions SET status='reversed' WHERE id=@source_id AND household_id=@household;

INSERT INTO audit_logs(household_id,actor,action,entity,entity_id,payload_json)
SELECT household_id,created_by,'reverse_transaction','transaction',id,JSON_OBJECT('entry_id','pfm-family-reversal-36071')
FROM transactions WHERE id=@source_id AND household_id=@household
UNION ALL
SELECT household_id,created_by,'correct_transaction','transaction','pfm-family-transfer-36071',JSON_OBJECT('original_id',id)
FROM transactions WHERE id=@source_id AND household_id=@household;

SELECT id,type,status,amount_minor FROM transactions
WHERE household_id=@household AND id IN (@source_id,'pfm-family-transfer-36071');
SELECT l.account_code, SUM(l.debit_minor-l.credit_minor) AS change_minor
FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
WHERE e.household_id=@household AND e.id IN ('pfm-family-reversal-36071','pfm-family-entry-36071')
GROUP BY l.account_code;
SET @finish = IF(COALESCE(@pfm_apply,0)=1,'COMMIT','ROLLBACK');
PREPARE pfm_finish FROM @finish;
EXECUTE pfm_finish;
DEALLOCATE PREPARE pfm_finish;
