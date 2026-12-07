-- Pack EV now counts cards from $0.50 (was $1) and never counts basic lands.
-- Drop the stored history so the next EV refresh rebuilds it from MTGJSON's
-- 90-day prices with the new rule, keeping the 2-week change honest.
DELETE FROM pack_ev;
