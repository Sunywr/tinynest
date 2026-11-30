CREATE TABLE IF NOT EXISTS investment_dividend_reminders (
    household_id VARCHAR(191) NOT NULL,
    id VARCHAR(191) NOT NULL,
    account_id VARCHAR(191) NOT NULL,
    holding_id VARCHAR(191) NOT NULL,
    record_on VARCHAR(10) NOT NULL,
    payable_on VARCHAR(10) NOT NULL,
    expected_minor BIGINT NOT NULL,
    resolution VARCHAR(16),
    PRIMARY KEY (household_id, id),
    FOREIGN KEY (household_id) REFERENCES households(id),
    FOREIGN KEY (account_id) REFERENCES investment_accounts(id),
    FOREIGN KEY (holding_id) REFERENCES investment_holdings(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS investment_history (
    household_id VARCHAR(191) NOT NULL,
    source_id BIGINT NOT NULL,
    account_id VARCHAR(191) NOT NULL,
    occurred_on VARCHAR(10) NOT NULL,
    kind VARCHAR(16) NOT NULL,
    amount_minor BIGINT NOT NULL,
    note TEXT NOT NULL,
    PRIMARY KEY (household_id, source_id),
    INDEX investment_history_period (household_id, occurred_on, source_id),
    FOREIGN KEY (household_id) REFERENCES households(id),
    FOREIGN KEY (account_id) REFERENCES investment_accounts(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS investment_month_end (
    household_id VARCHAR(191) NOT NULL,
    account_id VARCHAR(191) NOT NULL,
    observed_on VARCHAR(10) NOT NULL,
    total_minor BIGINT NOT NULL,
    PRIMARY KEY (household_id, account_id, observed_on),
    FOREIGN KEY (household_id) REFERENCES households(id),
    FOREIGN KEY (account_id) REFERENCES investment_accounts(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
