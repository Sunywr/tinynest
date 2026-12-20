CREATE TABLE IF NOT EXISTS work_settings (
  household_id VARCHAR(191) NOT NULL,
  user_id VARCHAR(191) NOT NULL,
  period_key VARCHAR(10) NOT NULL,
  data_json TEXT NOT NULL,
  revision BIGINT NOT NULL,
  PRIMARY KEY (household_id,user_id,period_key),
  FOREIGN KEY (household_id) REFERENCES households(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS work_day_records (
  household_id VARCHAR(191) NOT NULL,
  user_id VARCHAR(191) NOT NULL,
  period_key VARCHAR(10) NOT NULL,
  data_json TEXT NOT NULL,
  revision BIGINT NOT NULL,
  PRIMARY KEY (household_id,user_id,period_key),
  FOREIGN KEY (household_id) REFERENCES households(id) ON DELETE CASCADE,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS work_calendar_years (
  calendar_year INTEGER PRIMARY KEY,
  source_url VARCHAR(255) NOT NULL,
  fetched_at BIGINT NOT NULL,
  digest VARCHAR(64) NOT NULL,
  days_json TEXT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
