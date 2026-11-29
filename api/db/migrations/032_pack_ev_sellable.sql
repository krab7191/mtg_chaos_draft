-- Pack EV now counts only cards that sell as singles (priced $1 or more);
-- bulk counts as $0. The stored history used the old sum, so drop it: the
-- next EV refresh finds no days and rebuilds a weekly history from MTGJSON's
-- 90-day prices with the new rule, keeping the 2-week change honest.
DELETE FROM pack_ev;
