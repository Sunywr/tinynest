CREATE TABLE IF NOT EXISTS properties (
    household_id TEXT NOT NULL REFERENCES households(id),
    id TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    payload TEXT NOT NULL,
    PRIMARY KEY (household_id, id)
);
