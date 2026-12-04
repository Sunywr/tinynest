ALTER TABLE investment_holdings ADD COLUMN trade_fee_rate_ppm INTEGER;
ALTER TABLE investment_operations ADD COLUMN trade_fee_rate_ppm INTEGER;
ALTER TABLE investment_operations ADD COLUMN gross_amount_minor INTEGER;
