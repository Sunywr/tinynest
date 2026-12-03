CREATE TABLE IF NOT EXISTS investment_history_corrections (
  household_id TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  occurred_on VARCHAR(10) NOT NULL,
  amount_minor INTEGER NOT NULL,
  note TEXT NOT NULL,
  PRIMARY KEY (household_id, source_id),
  FOREIGN KEY (household_id) REFERENCES households(id)
);
