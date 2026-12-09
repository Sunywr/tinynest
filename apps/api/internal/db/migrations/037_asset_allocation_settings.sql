CREATE TABLE IF NOT EXISTS asset_allocation_settings (
  household_id TEXT PRIMARY KEY NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  settings_json TEXT NOT NULL,
  revision INTEGER NOT NULL
);
