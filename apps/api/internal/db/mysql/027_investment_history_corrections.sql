CREATE TABLE IF NOT EXISTS investment_history_corrections (
  household_id VARCHAR(191) NOT NULL,
  source_id BIGINT NOT NULL,
  occurred_on VARCHAR(10) NOT NULL,
  amount_minor BIGINT NOT NULL,
  note TEXT NOT NULL,
  PRIMARY KEY (household_id, source_id),
  FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
