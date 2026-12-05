import { describe, it, expect } from 'vitest';
import { computeSortedSets, type Pack } from './collection';

const p = (id: number, setName: string, qty: number, price: number | null = 10): Pack => ({
  id, setName, productType: 'draft_booster', quantity: qty, marketPrice: price, cardsPerPack: 15,
});

describe('computeSortedSets', () => {
  describe('name sort', () => {
    it('groups packs by setName', () => {
      const packs = [p(1, 'Zendikar', 2), p(2, 'Zendikar', 1), p(3, 'Alpha', 3)];
      const result = computeSortedSets(packs, 'name', 'asc');
      expect(result.map(([k]) => k)).toEqual(['Alpha', 'Zendikar']);
      expect(result[1][1].map(x => x.id)).toEqual([1, 2]);
    });

    it('sorts sets descending', () => {
      const packs = [p(1, 'Alpha', 1), p(2, 'Zendikar', 1)];
      const result = computeSortedSets(packs, 'name', 'desc');
      expect(result[0][0]).toBe('Zendikar');
    });

    it('puts zero-qty packs last within a set', () => {
      const packs = [p(1, 'Alpha', 0), p(2, 'Alpha', 2), p(3, 'Alpha', 0), p(4, 'Alpha', 5)];
      const [, setPacks] = computeSortedSets(packs, 'name', 'asc')[0];
      expect(setPacks.map(x => x.id)).toEqual([2, 4, 1, 3]);
    });
  });

  describe('qty sort', () => {
    it('returns each pack as its own group', () => {
      const packs = [p(1, 'Alpha', 3), p(2, 'Beta', 1)];
      const result = computeSortedSets(packs, 'qty', 'asc');
      expect(result).toHaveLength(2);
      expect(result.every(([, ps]) => ps.length === 1)).toBe(true);
    });

    it('sorts ascending by quantity', () => {
      const packs = [p(1, 'Alpha', 3), p(2, 'Beta', 1)];
      const result = computeSortedSets(packs, 'qty', 'asc');
      expect(result[0][1][0].id).toBe(2);
    });

    it('sorts descending by quantity', () => {
      const packs = [p(1, 'Alpha', 1), p(2, 'Beta', 3)];
      const result = computeSortedSets(packs, 'qty', 'desc');
      expect(result[0][1][0].id).toBe(2);
    });
  });

  describe('price sort', () => {
    it('sorts ascending by price', () => {
      const packs = [p(1, 'Alpha', 1, 20), p(2, 'Beta', 1, 5)];
      const result = computeSortedSets(packs, 'price', 'asc');
      expect(result[0][1][0].id).toBe(2);
    });

    it('treats null price as 0', () => {
      const packs = [p(1, 'Alpha', 1, null), p(2, 'Beta', 1, 5)];
      const result = computeSortedSets(packs, 'price', 'asc');
      expect(result[0][1][0].id).toBe(1);
    });
  });

  describe('release sort', () => {
    const r = (id: number, setName: string, releasedAt?: string): Pack => ({ ...p(id, setName, 1), releasedAt });
    it('groups by set, orders by release with ties by name, and keeps undated sets last by name', () => {
      const packs = [r(1, 'Undated B'), r(2, 'Old', '2001-01-01'), r(3, 'New B', '2024-05-01'), r(4, 'Undated A'),
        r(5, 'New A', '2024-05-01'), r(6, 'Old', '2001-01-01')];
      const names = (dir: 'asc' | 'desc') => computeSortedSets(packs, 'released', dir).map(([n]) => n);
      expect(names('desc')).toEqual(['New A', 'New B', 'Old', 'Undated A', 'Undated B']);
      expect(names('asc')).toEqual(['Old', 'New A', 'New B', 'Undated A', 'Undated B']);
      expect(computeSortedSets(packs, 'released', 'asc')[0][1].map(x => x.id)).toEqual([2, 6]);
    });
  });
});
