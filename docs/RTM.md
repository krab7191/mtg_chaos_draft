# MTG Chaos Draft: requirements

> Every question, bug, decision and planned item gets a row here **before** work on it starts.
> Status: 🔴 not started · 🟡 in progress, or waiting on something named in the row · 🟢 done and verified
> Priority: P0 = broken or blocking · P1 = soon · P2 = nice to have
> Evidence says briefly what proves a row. Older open items are still in [TODO.md](../TODO.md).

## 1. Prices and signals

| ID | Requirement | P | Status | Evidence / notes |
|----|-------------|---|--------|------------------|
| PRICE-001 | "MTGStocks unreachable, using prices from 4 days ago" (user, 2026-12-26): prices update daily again | P0 | 🟡 | Server logs 2026-12-26: every read times out connecting to the home proxy (`10.13.13.1:1080`, on the Pi, over WireGuard); MTGStocks isn't refusing us. Cause confirmed with `wg show`: home's address changed, last handshake 4 days ago, and the server still calls the old one (WireGuard looks a name up only when it starts). Tunnel back 2026-12-26 (handshake seen in wg-easy). 🟢 once the site shows today's prices |
| PRICE-006 | The tunnel recovers by itself when home's address changes | P1 | 🟢 | Cause confirmed (PRICE-001). WireGuard's own `reresolve-dns.sh` run every 5 minutes on the server (`/etc/cron.d/wg-reresolve`): it looks the name up again once handshakes stop. Installed 2026-12-26 and ran cleanly; not yet seen through a real address change |
| PRICE-007 | Keep a daily record of every store listing's price (user, 2026-12-26: "I like the plan"), so a discount can be judged against that store's own past | P0 | 🟢 | `store_offer_history`: each listing's lowest price per day, kept for good, starting with the listings already stored. `TestReplaceStoreOffers_KeepsADailyRecord`. Judging discounts with it needs a few months of days |
| PRICE-008 | A phone alert when prices stop updating, and when they're back (user, 2026-12-26) | P0 | 🟢 | After 24 hours without a successful read, checked every 2 hours; once per outage, and once when back. `TestStaleMessage`, `TestNotifyStale_OutageAndRecovery`. Phone alerts confirmed working on the server (user, 2026-12-26) |
| PRICE-009 | Test a "good day to buy" rule on held-out sets (user, 2026-12-26) | P1 | 🟢 | Tested 2026-12-26: no rule passed. See Findings, Buying rules |
| PRICE-010 | The quarterly backtest proposed a "better" Collector floor rule (user, 2026-12-26): apply or dismiss, and only call a rule better when it is | P1 | 🟢 | Not better: 38% of alerts near the low against 32%, but on fewer products (41% against 49% of 80), so about 12 good alerts either way, and bought further above the low (median 18% against 14%). Advice: dismiss. Agreed 2026-12-26: no more floor proposals unless floors prove to beat an ordinary day (`TestWorthProposing`) |
| PRICE-002 | Possible floors shows only prices at their low now (user, 2026-12-26: Lorwyn Eclipsed at $108 against about $101 in November; same for Marvel Super Heroes) | P1 | 🟢 | Rule was 5% over the low (Collector 20%), low up to 60 days old. Now 2%, never over 3%. `TestFloor_MustBeAtTheLowNow`, `TestLoadFloorRules_ReplacesRulesAllowingPricesOffTheLow`; goldens reviewed |
| PRICE-003 | Watch alert is a dollar price, not a percentage below release (user, 2026-12-26) | P1 | 🟢 | Alerts at or under the price. Percentages set earlier are converted. `TestAlertPrice`, `TestAlertsFor_PriceAlert`, `Trends.test.ts` |
| PRICE-004 | Are packs cheaper in January? (user, 2026-12-26) | P1 | 🟢 | No, not in 2021–2026 history: see Findings |
| PRICE-005 | Reality Fracture Collector box at an all-time low: why no alert, and buy or wait? (user, 2026-12-26) | P1 | 🟢 | New lows raise no alert because buying at them hasn't beaten a typical day: see Findings |

## 2. Pages

| ID | Requirement | P | Status | Evidence / notes |
|----|-------------|---|--------|------------------|
| PAGE-001 | Best Deals says why it's empty (user, 2026-12-26: spinner, then blank) | P0 | 🟢 | Listings over 2 days old are hidden, so an outage emptied it. It now names the stores and when they were last read. `BestDeals.test.ts`, `TestBestDeals_OldListings`. Deals return with PRICE-001 |
| PAGE-002 | Collection rows stay put while tapping − / + | P1 | 🟢 | `CollectionList.order.test.ts` |
| PAGE-003 | "Buy today?" page (user, 2026-12-26: "look every day and decide if buying is the right time"): boxes 2–4 months old and the most to pay for each | P1 | 🟢 | `/admin/buytoday`, on trial from 2026-12-26 (user: "We'll test it out to see if it's actually a good idea over several weeks"). A store under market goes to the top; that will be rare: Card Kingdom was under market, delivered, on 10 of 191 boxes in stock (median 24% over), and CardTrader boxes aren't read. `buytoday.test.ts`, `BuyToday.test.ts` |
| PAGE-006 | Filter bar: hide every set and pack type with 5+ in the collection, and hide Jumpstart, in all lists (user, 2026-12-26) | P1 | 🟢 | Trends (table and alerts), Cheap Packs (refills to 10), store listings, Best Deals, Buy Today. `TestStockOnListings`, `TestCheapest_HideStock`, `deals.test.ts`, `FilterBar.details.test.ts` |
| PAGE-005 | Show TCGplayer's lowest listing for the boxes on "Buy today?", so the page can answer yes or no by itself | P1 | 🟡 | MTGStocks has a daily "low" per product (not in the bulk catalog). Unverified for boxes: compare it with the real listings (shipping, sealed, English) before using it |
| PAGE-004 | Judge the "Buy today?" trial: did its picks cost less than buying at market on an ordinary day of the same months? | P1 | 🔴 | From about 2027-02, out of `store_offer_history` and `price_history` |

## 3. Build, deploy, tooling

| ID | Requirement | P | Status | Evidence / notes |
|----|-------------|---|--------|------------------|
| OPS-001 | Run everything CI runs, and deploy, from this machine while GitHub Actions is out of minutes (user, 2026-12-26) | P0 | 🟡 | `make ci-local`; `make deploy-local` (smoke test, backup, health check, old images kept). First real deploy 2026-12-26 (user) |
| OPS-002 | No mutation runs in GitHub Actions (user, 2026-12-26) | P1 | 🟢 | `mutation.yml` removed; it used 487 of about 617 workflow minutes in December. `make mutation` locally now and then |
| OPS-006 | `deploy-local` and GitHub both deployed v0.7.0 on 2026-12-26; the second tag push failed | P1 | 🟢 | Harmless (same commit). The script now stops when GitHub is deploying or has deployed the commit, and accepts its tag |
| OPS-003 | Mutation run failed on Dec 21 | P1 | 🟢 | Frontend, two causes: the audit test read a file outside Stryker's sandbox (now skipped there), and a loop in `Finance.svelte` that Stryker turned into invalid code (now plain HTML). `npx stryker run --dryRunOnly` passes, 713 tests. API: GitHub killed the runner at 2 h 40 min, cause not confirmed; moot with OPS-002 |
| OPS-004 | Dependabot PRs #20 and #21 | P1 | 🟢 | Applied, with Node 26.15.1 everywhere. `domutils` patched through an override (2 high advisories); remove it once `svgo` uses `css-select` 7 |
| OPS-006 | A failing Go test fails `make test-api`, and so CI | P0 | 🟢 | Found 2026-12-26: a pipe hid the exit code, so only low coverage could fail it. Proved with a deliberately failing test: exit 0 before, 2 after |
| OPS-005 | Investigate Go garbage collector tuning (user, 2026-12-26: "at some point") | P2 | 🔴 | Measure first: heap and GC time during the daily card-price run (512 MB limit; killed at 256 MB in Nov 2026) and on page loads. Then try `GOMEMLIMIT` / `GOGC` |

## Findings

**January (PRICE-004).** Products under 3 years old, 30-day change from the 20th of each month, compared
with the usual change at that age. From Dec 20 to Jan 20: +0.7 points for regular, +1.3 for Collector. From
Jan 20 to Feb 19: +0.4 for both. Five Decembers and four Januaries, so a small effect could be missed.

**Collector boxes 85 days after release (PRICE-005).** Median change, and how many rose.

| Group | Next 30 days | Next 90 days | Next year |
| --- | --- | --- | --- |
| Released before June 2023 | −3.7% (4 of 15) | −10.7% (3 of 15) | −22% (2 of 14) |
| Released since June 2023 | +2.3% (15 of 22) | +5.7% (16 of 21) | +48% (17 of 17) |
| Any release, just fell 8%+ in two weeks to a new low (46–150 days old) | −1.7% (6 of 16) | −3.9% (6 of 15) | −5% (5 of 13) |

**Buying age (PRICE-009).** 79 booster boxes released since 2019 with 18+ months of prices (to 2026-11-19). Median price
at each age against the box's own average over its first 18 months; negative is cheaper.

| Released | 1 month | 3 months | 6 months | 12 months | 15 months |
| --- | --- | --- | --- | --- | --- |
| Collector, since June 2023 (17) | −19% | −18% | −14% | +9% | +21% |
| Regular, since June 2023 (20) | −3% | −7% | −4% | +2% | +6% |
| Collector, before (15) | +21% | +13% | +1% | −6% | −10% |
| Regular, before (27) | +10% | +3% | 0% | −2% | −5% |

**Buying rules (PRICE-009).** The same 79 boxes. Twelve rules: buy the first day the price is at or within 2% of its low
so far, or 3% or 5% back up from it, between 30–180, 60–180 or 60–270 days after release; otherwise on the last day.
Average paid against simply buying at 3 months (negative is cheaper), with the 95% range. The 60–180 day versions:

| Rule | Collector since June 2023 | Collector before | Regular since June 2023 | Regular before |
| --- | --- | --- | --- | --- |
| At its low | +6% (+1 to +13) | +2% (−4 to +6) | 0% (−4 to +2) | 0% (−2 to +2) |
| Within 2% of its low | +3% (−2 to +8) | +2% (−3 to +6) | 0% (−3 to +3) | +1% (−1 to +3) |
| 3% up from its low | −1% (−4 to +2) | +1% (−3 to +5) | +2% (−1 to +5) | +1% (−2 to +4) |
| 5% up from its low | −1% (−4 to +2) | −3% (−7 to 0) | 0% (−3 to +3) | 0% (−4 to +3) |
| Simply 4 months | +3% (0 to +5) | −4% (−9 to 0) | +1% (−2 to +4) | −2% (−4 to −1) |
| Simply 6 months | +9% (+3 to +15) | −9% (−13 to −5) | +3% (−2 to +7) | −5% (−9 to −1) |
