-- One row per store listing per day (UTC): its lowest price that day. Kept
-- for good, so a discount can be judged against the store's own past.
-- available: in stock at some read that day; price is then the lowest
-- in-stock price, otherwise the lowest listed one.
CREATE TABLE IF NOT EXISTS store_offer_history (
    store        TEXT          NOT NULL,
    url          TEXT          NOT NULL,
    day          DATE          NOT NULL,
    mtgstocks_id INTEGER       NOT NULL,
    language     TEXT          NOT NULL,
    price        NUMERIC(10,2) NOT NULL CHECK (price > 0),
    available    BOOLEAN       NOT NULL,
    PRIMARY KEY (store, url, day)
);
CREATE INDEX IF NOT EXISTS store_offer_history_product ON store_offer_history (mtgstocks_id, day);

-- Start with the listings already here, on the day they were read.
INSERT INTO store_offer_history (store, url, day, mtgstocks_id, language, price, available)
SELECT store, url, (seen_at AT TIME ZONE 'UTC')::date, mtgstocks_id, language, price, available
FROM store_offers
ON CONFLICT DO NOTHING;
