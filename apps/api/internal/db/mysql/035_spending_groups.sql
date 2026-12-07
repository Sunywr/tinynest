SET @ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='categories' AND column_name='spending_group'),
  'SELECT 1',
  'ALTER TABLE categories ADD COLUMN spending_group VARCHAR(16) NULL');
PREPARE stmt FROM @ddl;
EXECUTE stmt;
DEALLOCATE PREPARE stmt;
