// @vitest-environment node
// What the pages say about real products: the API's audit sample (built by
// the Go test TestAudit_RealWorld from this server's real history, catalog
// and Card Kingdom listings) worded by the same functions the pages use.
// Any change in wording or numbers shows up as a diff of
// audit.sentences.golden.txt to review. Regenerate with:
//   UPDATE_GOLDEN=1 npx vitest run src/tests/audit.test.ts
import { describe, it, expect } from 'vitest';
import { readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { rank, reasons, isDeal, perPackText, type Candidate } from '../lib/bestdeals';
import { lifecycleText, fewSalesText, money, type RowLifecycle } from '../lib/trends';
import { NO_FILTERS } from '../lib/deals';

const sampleFile = fileURLToPath(new URL('../../../api/handlers/testdata/audit_page.golden.json', import.meta.url));
const goldenFile = fileURLToPath(new URL('./audit.sentences.golden.txt', import.meta.url));

interface Entry {
  row: { setName: string; productType: string; releasedAt: string; marketPrice?: number; signal?: string; priceChanges?: number; lifecycle?: RowLifecycle };
  deals: Candidate[] | null;
}

// The server's shipping defaults (Card Kingdom's are confirmed: its candidates carry delivered).
const ship = { perOrder: { CardTrader: 5, TCGplayer: 4 }, packsPerOrder: 3 };

function words(entries: Entry[]): string {
  const out: string[] = [];
  for (const { row, deals } of entries) {
    out.push(`## ${row.setName} ${row.productType} (released ${row.releasedAt || 'unknown'})`);
    out.push(`Trends: ${row.marketPrice != null ? money(row.marketPrice) : 'no price'} · signal ${row.signal ?? 'none'}`);
    if (fewSalesText(row.priceChanges)) out.push(`  ${fewSalesText(row.priceChanges)}`);
    if (row.lifecycle) {
      const l = lifecycleText(row.lifecycle, row.releasedAt);
      out.push(`  Lifecycle: ${l.label}${l.sub ? ` (${l.sub})` : ''}`);
      out.push(`    ${l.title}`);
    }
    for (const r of rank(deals ?? [], NO_FILTERS, ship)) {
      out.push(`Best deals: ${r.store} ${money(r.delivered)}${perPackText(r) ? ` (${perPackText(r)})` : ''} — ${isDeal(r) ? 'a deal' : 'not a deal'}`);
      for (const why of reasons(r)) out.push(`  ${why}`);
    }
    out.push('');
  }
  return out.join('\n');
}

// Stryker runs the tests in a copy of frontend/ alone, without the API's
// sample; like the Go audit, this one isn't run per mutant.
const inStryker = import.meta.url.includes('/.stryker-tmp/');

describe.skipIf(inStryker)('audit: what the pages say about real products', () => {
  it('matches the recorded sentences', () => {
    const got = words(JSON.parse(readFileSync(sampleFile, 'utf8')) as Entry[]);
    if (process.env.UPDATE_GOLDEN) writeFileSync(goldenFile, got);
    expect(got).toBe(readFileSync(goldenFile, 'utf8'));
  });
});
