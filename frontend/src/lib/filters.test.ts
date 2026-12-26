import { describe, it, expect, afterEach, vi } from 'vitest';
import {
  filters, FILTERS_KEY, setLanguages, setMaxPrice, setShowOver, setHideOwned, setHideJumpstart, clearFilters, onLanguagesChange, withinMax,
} from './filters.svelte';
import { NO_FILTERS } from './deals';

const saved = () => JSON.parse(localStorage.getItem(FILTERS_KEY) ?? 'null');

afterEach(() => {
  onLanguagesChange(null);
  clearFilters();
  localStorage.clear();
  vi.resetModules();
});

describe('shared filters', () => {
  it('keeps the key the Cheap Packs filters used', () => {
    expect(FILTERS_KEY).toBe('storeListingFilters');
  });

  it('saves every change in this browser', () => {
    setMaxPrice(12);
    expect(saved().maxPrice).toBe(12);
    setShowOver(true);
    expect(saved().showOver).toBe(true);
    setHideOwned(true);
    expect([saved().hideOwned, saved().hideJumpstart]).toEqual([true, false]);
    setHideJumpstart(true);
    expect(saved().hideJumpstart).toBe(true);
    setLanguages(['ja']);
    expect(saved().languages).toEqual(['ja']);
    clearFilters();
    expect(saved()).toEqual(NO_FILTERS);
  });

  it('only takes a positive, finite max price', () => {
    for (const bad of [0, -1, Number.NaN, Infinity, null]) {
      setMaxPrice(5);
      setMaxPrice(bad);
      expect(filters.maxPrice).toBeNull();
    }
    setMaxPrice(0.5);
    expect(filters.maxPrice).toBe(0.5);
  });

  it('lets a price at exactly the max through, and any price with no max', () => {
    setMaxPrice(10);
    expect(withinMax(10)).toBe(true);
    expect(withinMax(10.01)).toBe(false);
    expect(withinMax(undefined)).toBe(true);
    clearFilters();
    expect(withinMax(1e9)).toBe(true);
  });

  it('tells the admin bar about language changes, unless asked not to', () => {
    const calls: (string[] | null)[] = [];
    onLanguagesChange(l => calls.push(l));
    setLanguages(['de'], false);
    expect(calls).toEqual([]);
    setLanguages(['fr']);
    expect(calls).toEqual([['fr']]);
    clearFilters(); // had languages: reports "all"
    expect(calls).toEqual([['fr'], null]);
    clearFilters(); // nothing to report
    setMaxPrice(3);
    clearFilters();
    expect(calls).toEqual([['fr'], null]);
  });

  it('follows the filters key changing in another tab, and nothing else', () => {
    localStorage.setItem(FILTERS_KEY, JSON.stringify({ maxPrice: 7 }));
    window.dispatchEvent(new StorageEvent('storage', { key: 'somethingElse' }));
    expect(filters.maxPrice).toBeNull();
    window.dispatchEvent(new StorageEvent('storage', { key: FILTERS_KEY }));
    expect(filters).toEqual({ ...NO_FILTERS, maxPrice: 7 });
  });

  it('starts from no filters with nothing saved, or something unreadable', async () => {
    localStorage.clear();
    vi.resetModules();
    expect({ ...(await import('./filters.svelte')).filters }).toEqual(NO_FILTERS);
    localStorage.setItem(FILTERS_KEY, '{not json');
    vi.resetModules();
    expect({ ...(await import('./filters.svelte')).filters }).toEqual(NO_FILTERS);
    localStorage.setItem(FILTERS_KEY, JSON.stringify({ showOver: true }));
    vi.resetModules();
    expect({ ...(await import('./filters.svelte')).filters }).toEqual({ ...NO_FILTERS, showOver: true });
  });
});
