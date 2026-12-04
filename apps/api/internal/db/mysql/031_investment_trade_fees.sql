SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_holdings' AND column_name='trade_fee_rate_ppm'),
  'SELECT 1',
  'ALTER TABLE investment_holdings ADD COLUMN trade_fee_rate_ppm BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='trade_fee_rate_ppm'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN trade_fee_rate_ppm BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='gross_amount_minor'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN gross_amount_minor BIGINT NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
