CREATE TABLE IF NOT EXISTS investment_dividend_reminders (
    household_id TEXT NOT NULL REFERENCES households(id),
    id TEXT NOT NULL,
    account_id TEXT NOT NULL REFERENCES investment_accounts(id),
    holding_id TEXT NOT NULL REFERENCES investment_holdings(id),
    record_on TEXT NOT NULL,
    payable_on TEXT NOT NULL,
    expected_minor INTEGER NOT NULL,
    resolution TEXT,
    PRIMARY KEY (household_id, id)
);

CREATE TABLE IF NOT EXISTS investment_history (
    household_id TEXT NOT NULL REFERENCES households(id),
    source_id INTEGER NOT NULL,
    account_id TEXT NOT NULL REFERENCES investment_accounts(id),
    occurred_on TEXT NOT NULL,
    kind TEXT NOT NULL,
    amount_minor INTEGER NOT NULL,
    note TEXT NOT NULL,
    PRIMARY KEY (household_id, source_id)
);
CREATE INDEX IF NOT EXISTS investment_history_period ON investment_history(household_id, occurred_on, source_id);

CREATE TABLE IF NOT EXISTS investment_month_end (
    household_id TEXT NOT NULL REFERENCES households(id),
    account_id TEXT NOT NULL REFERENCES investment_accounts(id),
    observed_on TEXT NOT NULL,
    total_minor INTEGER NOT NULL,
    PRIMARY KEY (household_id, account_id, observed_on)
);
