CREATE INDEX IF NOT EXISTS idx_tx_household_status_sort ON transactions(household_id, status, occurred_on, created_at);
CREATE INDEX IF NOT EXISTS idx_tx_household_sort ON transactions(household_id, occurred_on, created_at);
