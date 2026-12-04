SET @ddl := IF(
 EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
   AND table_name='investment_operations' AND column_name='valuation_price_micros'),
 'SELECT 1',
 'ALTER TABLE investment_operations ADD COLUMN valuation_price_micros BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
SET @ddl := IF(
 EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
   AND table_name='investment_operations' AND column_name='opening_price_micros'),
 'SELECT 1',
 'ALTER TABLE investment_operations ADD COLUMN opening_price_micros BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
