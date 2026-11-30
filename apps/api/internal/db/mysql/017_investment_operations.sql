CREATE TABLE IF NOT EXISTS investment_operations (
  household_id VARCHAR(191) NOT NULL,
  id VARCHAR(191) NOT NULL,
  account_id VARCHAR(191) NOT NULL,
  holding_id VARCHAR(191) NOT NULL,
  action VARCHAR(32) NOT NULL,
  occurred_on VARCHAR(10) NOT NULL,
  cash_minor BIGINT NOT NULL,
  quantity_micros BIGINT NOT NULL,
  net_cost_minor BIGINT NOT NULL,
  sequence_no BIGINT NOT NULL,
  entry_id VARCHAR(191),
  PRIMARY KEY (household_id, id),
  UNIQUE (household_id, holding_id, sequence_no),
  FOREIGN KEY (household_id) REFERENCES households(id)
);
