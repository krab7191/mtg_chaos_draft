import { describe, it, expect, vi } from 'vitest';

describe('chart range', () => {
  it('reads a remembered range, ignoring anything unknown, and saves picks', async () => {
    localStorage.setItem('priceChartRange', '6m');
    vi.resetModules();
    let m = await import('./chartRange.svelte');
    expect(m.chartRange.picked).toBe('6m');
    m.pickChartRange('3y');
    expect([m.chartRange.picked, localStorage.getItem(m.CHART_RANGE_KEY)]).toEqual(['3y', '3y']);

    localStorage.setItem('priceChartRange', 'forever');
    vi.resetModules();
    m = await import('./chartRange.svelte');
    expect(m.chartRange.picked).toBeNull();
  });

  it('works without storage (private mode)', async () => {
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('denied'); });
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('denied'); });
    vi.resetModules();
    const m = await import('./chartRange.svelte');
    expect(m.chartRange.picked).toBeNull();
    m.pickChartRange('3m');
    expect(m.chartRange.picked).toBe('3m'); // still applies on this page
    get.mockRestore(); set.mockRestore();
  });
});
