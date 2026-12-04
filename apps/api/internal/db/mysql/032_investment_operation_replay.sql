SET @ddl := IF(
 EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
   AND table_name='investment_operations' AND column_name='break_even_micros'),
 'SELECT 1',
 'ALTER TABLE investment_operations ADD COLUMN break_even_micros BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
SET @ddl := IF(
 EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
   AND table_name='investment_operations' AND column_name='dividend_reminder_id'),
 'SELECT 1',
 'ALTER TABLE investment_operations ADD COLUMN dividend_reminder_id VARCHAR(191) NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
