SET @opening_investment_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='opening_investment_minor'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN opening_investment_minor BIGINT NULL');
PREPARE opening_investment_stmt FROM @opening_investment_ddl;
EXECUTE opening_investment_stmt;
DEALLOCATE PREPARE opening_investment_stmt;

SET @dividend_holding_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history' AND column_name='dividend_holding_id'),
  'SELECT 1',
  'ALTER TABLE investment_history ADD COLUMN dividend_holding_id VARCHAR(191) NULL');
PREPARE dividend_holding_stmt FROM @dividend_holding_ddl;
EXECUTE dividend_holding_stmt;
DEALLOCATE PREPARE dividend_holding_stmt;
