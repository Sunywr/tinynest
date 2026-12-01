CREATE TABLE IF NOT EXISTS investment_return_estimates (
  household_id VARCHAR(191) NOT NULL,
  account_id VARCHAR(191) NOT NULL,
  from_on VARCHAR(10) NOT NULL,
  through_on VARCHAR(10) NOT NULL,
  closing_minor BIGINT NOT NULL,
  profit_minor BIGINT NOT NULL,
  PRIMARY KEY (household_id, account_id, from_on),
  FOREIGN KEY (household_id) REFERENCES households(id),
  FOREIGN KEY (account_id) REFERENCES investment_accounts(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
