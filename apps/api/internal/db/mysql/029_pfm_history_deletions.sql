SET @pfm_history_deleted_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history_corrections' AND column_name='deleted'),
  'SELECT 1',
  'ALTER TABLE investment_history_corrections ADD COLUMN deleted TINYINT NOT NULL DEFAULT 0');
PREPARE pfm_history_deleted_stmt FROM @pfm_history_deleted_ddl;
EXECUTE pfm_history_deleted_stmt;
DEALLOCATE PREPARE pfm_history_deleted_stmt;
