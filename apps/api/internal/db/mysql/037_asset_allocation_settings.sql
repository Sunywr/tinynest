CREATE TABLE IF NOT EXISTS asset_allocation_settings (
  household_id VARCHAR(191) PRIMARY KEY,
  settings_json MEDIUMTEXT NOT NULL,
  revision BIGINT NOT NULL,
  FOREIGN KEY (household_id) REFERENCES households(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
