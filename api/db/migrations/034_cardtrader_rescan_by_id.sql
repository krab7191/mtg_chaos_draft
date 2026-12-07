-- Card Kingdom and CardTrader listings are now matched by the store's own
-- product id (storeids.go), not by title. Drop their stored listings, matched
-- by title, so none shows before the next refresh rereads them by id. Forget
-- past CardTrader scans too, so every set is rescanned once: title matching
-- missed packs (Jumpstart, Mystery Booster) that a set already marked scanned
-- would never pick up.
DELETE FROM store_offers WHERE store IN ('Card Kingdom', 'CardTrader');
DELETE FROM cardtrader_blueprints;
DELETE FROM cardtrader_expansions;
