SET @pfm_trade_action_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history' AND column_name='source_action'),
  'SELECT 1',
  'ALTER TABLE investment_history ADD COLUMN source_action VARCHAR(16) NULL');
PREPARE pfm_trade_action_stmt FROM @pfm_trade_action_ddl;
EXECUTE pfm_trade_action_stmt;
DEALLOCATE PREPARE pfm_trade_action_stmt;
