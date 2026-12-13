-- Gifted packs are logged next to purchases, valued at the market when they
-- were received (their cost basis), and kept out of deal comparisons.
ALTER TABLE pack_purchases ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'purchase';
ALTER TABLE pack_purchases DROP CONSTRAINT IF EXISTS pack_purchases_kind_check;
ALTER TABLE pack_purchases ADD CONSTRAINT pack_purchases_kind_check CHECK (kind IN ('purchase', 'gift'));

-- A pack's language. Foreign packs are separate rows from the English pack of
-- the same product, priced only from their own language's product.
ALTER TABLE collection_packs ADD COLUMN IF NOT EXISTS language TEXT NOT NULL DEFAULT 'en';
DROP INDEX IF EXISTS collection_packs_mtgstocks_id_key;
CREATE UNIQUE INDEX IF NOT EXISTS collection_packs_product_language_key
    ON collection_packs (mtgstocks_id, language)
    WHERE mtgstocks_id IS NOT NULL;

-- Packs added from a foreign MTGStocks product (e.g. "German Booster Pack")
-- take its language, as the app now does on adding them (productLanguage).
UPDATE collection_packs SET language = CASE
    WHEN name ~* '\m(japanese|jpn|jp)\M' THEN 'ja'
    WHEN name ~* '\mgerman\M' THEN 'de'
    WHEN name ~* '\mfrench\M' THEN 'fr'
    WHEN name ~* '\mitalian\M' THEN 'it'
    WHEN name ~* '\mspanish\M' THEN 'es'
    WHEN name ~* '\mportuguese\M' THEN 'pt'
    WHEN name ~* '\mchinese\M' THEN 'zh'
    WHEN name ~* '\mkorean\M' THEN 'ko'
    WHEN name ~* '\mrussian\M' THEN 'ru'
    ELSE language END;

-- Sales: what shipping cost the seller, apart from the marketplace's fee.
ALTER TABLE pack_disposals ADD COLUMN IF NOT EXISTS shipping NUMERIC NOT NULL DEFAULT 0;
ALTER TABLE pack_disposals DROP CONSTRAINT IF EXISTS pack_disposals_shipping_check;
ALTER TABLE pack_disposals ADD CONSTRAINT pack_disposals_shipping_check CHECK (shipping >= 0);
