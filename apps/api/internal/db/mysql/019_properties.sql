CREATE TABLE IF NOT EXISTS properties (
    household_id VARCHAR(191) NOT NULL,
    id VARCHAR(191) NOT NULL,
    revision BIGINT NOT NULL DEFAULT 1,
    payload TEXT NOT NULL,
    PRIMARY KEY (household_id, id),
    FOREIGN KEY (household_id) REFERENCES households(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_bin;
