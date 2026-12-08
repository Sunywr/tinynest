SET @idx1 := IF(
  EXISTS(SELECT 1 FROM information_schema.statistics WHERE table_schema=DATABASE()
    AND table_name='transactions' AND index_name='idx_tx_household_status_sort'),
  'SELECT 1',
  'CREATE INDEX idx_tx_household_status_sort ON transactions(household_id, status, occurred_on, created_at)');
PREPARE stmt1 FROM @idx1;
EXECUTE stmt1;
DEALLOCATE PREPARE stmt1;

SET @idx2 := IF(
  EXISTS(SELECT 1 FROM information_schema.statistics WHERE table_schema=DATABASE()
    AND table_name='transactions' AND index_name='idx_tx_household_sort'),
  'SELECT 1',
  'CREATE INDEX idx_tx_household_sort ON transactions(household_id, occurred_on, created_at)');
PREPARE stmt2 FROM @idx2;
EXECUTE stmt2;
DEALLOCATE PREPARE stmt2;
