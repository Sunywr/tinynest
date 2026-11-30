CREATE TABLE IF NOT EXISTS investment_manual_yields (
    household_id TEXT NOT NULL REFERENCES households(id),
    holding_id TEXT NOT NULL REFERENCES investment_holdings(id),
    yield_bp INTEGER NOT NULL CHECK (yield_bp BETWEEN 0 AND 100000),
    PRIMARY KEY (household_id, holding_id)
);
