SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history_corrections' AND column_name='trade_price_micros'),
  'SELECT 1',
  'ALTER TABLE investment_history_corrections ADD COLUMN trade_price_micros BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_history_corrections' AND column_name='trade_quantity_micros'),
  'SELECT 1',
  'ALTER TABLE investment_history_corrections ADD COLUMN trade_quantity_micros BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
