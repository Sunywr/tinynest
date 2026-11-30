CREATE TABLE IF NOT EXISTS investment_manual_yields (
    household_id VARCHAR(191) NOT NULL,
    holding_id VARCHAR(191) NOT NULL,
    yield_bp BIGINT NOT NULL CHECK (yield_bp BETWEEN 0 AND 100000),
    PRIMARY KEY (household_id, holding_id),
    FOREIGN KEY (household_id) REFERENCES households(id),
    FOREIGN KEY (holding_id) REFERENCES investment_holdings(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

SET @property_payload_ddl := IF(
  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE()
    AND table_name='properties' AND column_name='payload' AND data_type='text'),
  'ALTER TABLE properties MODIFY payload MEDIUMTEXT NOT NULL',
  'SELECT 1');
PREPARE property_payload_stmt FROM @property_payload_ddl;
EXECUTE property_payload_stmt;
DEALLOCATE PREPARE property_payload_stmt;
