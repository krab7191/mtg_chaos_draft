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
| PRICE-002 | Possible floors shows only prices at their low now (user, 2026-12-26: Lorwyn Eclipsed at $108 against about $101 in November; same for Marvel Super Heroes) | P1 | 🟢 | Rule was 5% over the low (Collector 20%), low up to 60 days old. Now 2%, never over 3%. `TestFloor_MustBeAtTheLowNow`, `TestLoadFloorRules_ReplacesRulesAllowingPricesOffTheLow`; goldens reviewed |
| PRICE-003 | Watch alert is a dollar price, not a percentage below release (user, 2026-12-26) | P1 | 🟢 | Alerts at or under the price. Percentages set earlier are converted. `TestAlertPrice`, `TestAlertsFor_PriceAlert`, `Trends.test.ts` |
| PRICE-004 | Are packs cheaper in January? (user, 2026-12-26) | P1 | 🟢 | No, not in 2021–2026 history: see Findings |
| PRICE-005 | Reality Fracture Collector box at an all-time low: why no alert, and buy or wait? (user, 2026-12-26) | P1 | 🟢 | New lows raise no alert because buying at them hasn't beaten a typical day: see Findings |

## 2. Pages

| ID | Requirement | P | Status | Evidence / notes |
|----|-------------|---|--------|------------------|
| PAGE-001 | Best Deals says why it's empty (user, 2026-12-26: spinner, then blank) | P0 | 🟢 | Listings over 2 days old are hidden, so an outage emptied it. It now names the stores and when they were last read. `BestDeals.test.ts`, `TestBestDeals_OldListings`. Deals return with PRICE-001 |
| PAGE-002 | Collection rows stay put while tapping − / + | P1 | 🟢 | `CollectionList.order.test.ts` |

## 3. Build, deploy, tooling

| ID | Requirement | P | Status | Evidence / notes |
|----|-------------|---|--------|------------------|
| OPS-001 | Run everything CI runs, and deploy, from this machine while GitHub Actions is out of minutes (user, 2026-12-26) | P0 | 🟡 | `make ci-local`; `make deploy-local` (smoke test, backup, health check, old images kept). First real deploy still to come |
| OPS-002 | No mutation runs in GitHub Actions (user, 2026-12-26) | P1 | 🟢 | `mutation.yml` removed; it used 487 of about 617 workflow minutes in December. `make mutation` locally now and then |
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
