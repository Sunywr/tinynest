SET @wealth_history_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history' AND column_name='wealth_holding_id'),
  'SELECT 1',
  'ALTER TABLE investment_history ADD COLUMN wealth_holding_id VARCHAR(191) NULL');
PREPARE wealth_history_stmt FROM @wealth_history_ddl;
EXECUTE wealth_history_stmt;
DEALLOCATE PREPARE wealth_history_stmt;
