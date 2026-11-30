CREATE TABLE IF NOT EXISTS pfm_sync_households (
    household_id TEXT PRIMARY KEY REFERENCES households(id),
    enabled INTEGER NOT NULL CHECK (enabled IN (0, 1))
);

CREATE TABLE IF NOT EXISTS pfm_sync_outbox (
    sequence_no INTEGER PRIMARY KEY AUTOINCREMENT,
    household_id TEXT NOT NULL REFERENCES households(id),
    operation TEXT NOT NULL CHECK (operation IN ('create', 'correct', 'reverse')),
    transaction_id TEXT NOT NULL,
    previous_id TEXT,
    payload_json TEXT NOT NULL,
    delivered_at TEXT,
    error_code TEXT,
    retry_at TEXT,
    bill_candidates_json TEXT,
    UNIQUE (household_id, operation, transaction_id)
);

CREATE TABLE IF NOT EXISTS pfm_sync_inbox (
    household_id TEXT NOT NULL REFERENCES households(id),
    event_id TEXT NOT NULL,
    transaction_id TEXT NOT NULL,
    payload_digest TEXT NOT NULL,
    PRIMARY KEY (household_id, event_id)
);

CREATE TABLE IF NOT EXISTS pfm_sync_bindings (
    household_id TEXT NOT NULL REFERENCES households(id),
    kind TEXT NOT NULL,
    local_id TEXT NOT NULL,
    pfm_id INTEGER NOT NULL,
    PRIMARY KEY (household_id, kind, local_id),
    UNIQUE (household_id, kind, pfm_id)
);

CREATE TABLE IF NOT EXISTS pfm_sync_links (
    household_id TEXT NOT NULL REFERENCES households(id),
    pfm_row_id INTEGER NOT NULL,
    transaction_id TEXT NOT NULL,
    PRIMARY KEY (household_id, pfm_row_id)
);

CREATE TABLE IF NOT EXISTS pfm_sync_repayments (
    household_id TEXT NOT NULL REFERENCES households(id),
    pfm_row_id INTEGER NOT NULL,
    debt_id INTEGER NOT NULL,
    previous_amount TEXT,
    next_amount TEXT,
    next_status INTEGER NOT NULL,
    prepayment_id INTEGER,
    PRIMARY KEY (household_id, pfm_row_id)
);

CREATE TABLE IF NOT EXISTS pfm_sync_bill_choices (
    household_id TEXT NOT NULL REFERENCES households(id),
    transaction_id TEXT NOT NULL,
    pfm_debt_id INTEGER NOT NULL,
    PRIMARY KEY (household_id, transaction_id)
);
