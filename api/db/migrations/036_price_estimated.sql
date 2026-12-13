-- A foreign pack with no product of its own is priced as a share of the
-- English pack's market price (handlers/packlang.go languageEstimates). The
-- flag marks that price as an estimate: shown with an asterisk.
ALTER TABLE collection_packs ADD COLUMN IF NOT EXISTS price_estimated BOOLEAN NOT NULL DEFAULT false;
