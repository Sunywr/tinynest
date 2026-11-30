CREATE TABLE IF NOT EXISTS pfm_sync_households (
    household_id VARCHAR(191) PRIMARY KEY,
    enabled TINYINT NOT NULL CHECK (enabled IN (0, 1)),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_inbox (
    household_id VARCHAR(191) NOT NULL,
    event_id VARCHAR(191) NOT NULL,
    transaction_id VARCHAR(191) NOT NULL,
    payload_digest CHAR(64) NOT NULL,
    PRIMARY KEY (household_id, event_id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_outbox (
    sequence_no BIGINT AUTO_INCREMENT PRIMARY KEY,
    household_id VARCHAR(191) NOT NULL,
    operation VARCHAR(16) NOT NULL CHECK (operation IN ('create', 'correct', 'reverse')),
    transaction_id VARCHAR(191) NOT NULL,
    previous_id VARCHAR(191),
    payload_json TEXT NOT NULL,
    delivered_at DATETIME(6),
    error_code VARCHAR(32),
    retry_at DATETIME(6),
    bill_candidates_json TEXT,
    UNIQUE (household_id, operation, transaction_id),
    INDEX pfm_sync_outbox_transaction (household_id, transaction_id, sequence_no),
    INDEX pfm_sync_outbox_pending (delivered_at, sequence_no),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_bindings (
    household_id VARCHAR(191) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    local_id VARCHAR(191) NOT NULL,
    pfm_id BIGINT NOT NULL,
    PRIMARY KEY (household_id, kind, local_id),
    UNIQUE (household_id, kind, pfm_id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_links (
    household_id VARCHAR(191) NOT NULL,
    pfm_row_id BIGINT NOT NULL,
    transaction_id VARCHAR(191) NOT NULL,
    PRIMARY KEY (household_id, pfm_row_id),
    INDEX pfm_sync_links_transaction (household_id, transaction_id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_repayments (
    household_id VARCHAR(191) NOT NULL,
    pfm_row_id BIGINT NOT NULL,
    debt_id BIGINT NOT NULL,
    previous_amount VARCHAR(40),
    next_amount VARCHAR(40),
    next_status INT NOT NULL,
    prepayment_id BIGINT,
    PRIMARY KEY (household_id, pfm_row_id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;

CREATE TABLE IF NOT EXISTS pfm_sync_bill_choices (
    household_id VARCHAR(191) NOT NULL,
    transaction_id VARCHAR(191) NOT NULL,
    pfm_debt_id BIGINT NOT NULL,
    PRIMARY KEY (household_id, transaction_id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
