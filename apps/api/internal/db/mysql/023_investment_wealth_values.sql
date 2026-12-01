CREATE TABLE IF NOT EXISTS investment_wealth_values (
  household_id VARCHAR(191) NOT NULL,
  account_id VARCHAR(191) NOT NULL,
  product_id BIGINT NOT NULL,
  observed_on VARCHAR(10) NOT NULL,
  net_value_minor BIGINT,
  PRIMARY KEY (household_id, account_id, product_id, observed_on),
  FOREIGN KEY (household_id) REFERENCES households(id),
  FOREIGN KEY (account_id) REFERENCES investment_accounts(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
