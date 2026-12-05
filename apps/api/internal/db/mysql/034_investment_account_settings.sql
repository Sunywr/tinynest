SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_accounts' AND column_name='display_name'),
  'SELECT 1',
  'ALTER TABLE investment_accounts ADD COLUMN display_name VARCHAR(191) NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;

SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_accounts' AND column_name='dividend_targets_minor'),
  'SELECT 1',
  'ALTER TABLE investment_accounts ADD COLUMN dividend_targets_minor TEXT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
