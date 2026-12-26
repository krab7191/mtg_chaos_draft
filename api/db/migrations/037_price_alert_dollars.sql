-- Watch alerts are a dollar price: alert at or under it. Alerts set earlier as
-- a drop from the release price (drop_alert) keep working: they're converted
-- when read (handlers/trends.go alertPrice), and replaced on the next edit.
ALTER TABLE price_watches ADD COLUMN IF NOT EXISTS price_alert NUMERIC(10,2) CHECK (price_alert IS NULL OR price_alert > 0);
