SET @fee_entry_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='fee_entry_id'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN fee_entry_id VARCHAR(191) NULL');
PREPARE fee_entry_stmt FROM @fee_entry_ddl;
EXECUTE fee_entry_stmt;
DEALLOCATE PREPARE fee_entry_stmt;

SET @fee_transaction_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='fee_transaction_id'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN fee_transaction_id VARCHAR(191) NULL');
PREPARE fee_transaction_stmt FROM @fee_transaction_ddl;
EXECUTE fee_transaction_stmt;
DEALLOCATE PREPARE fee_transaction_stmt;

SET @opening_quantity_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='investment_operations' AND column_name='opening_quantity_micros'),
  'SELECT 1',
  'ALTER TABLE investment_operations ADD COLUMN opening_quantity_micros BIGINT NULL');
PREPARE opening_quantity_stmt FROM @opening_quantity_ddl;
EXECUTE opening_quantity_stmt;
DEALLOCATE PREPARE opening_quantity_stmt;
