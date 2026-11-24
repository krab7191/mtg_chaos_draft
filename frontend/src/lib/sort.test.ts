import { describe, it, expect } from 'vitest';
import { nextSort, sortLabel } from './sort';

describe('sort buttons', () => {
  it('flips the active column, and starts names A–Z and numbers highest first', () => {
    expect(nextSort({ key: 'name', dir: 'asc' }, 'name', 'name')).toEqual({ key: 'name', dir: 'desc' });
    expect(nextSort({ key: 'name', dir: 'desc' }, 'name', 'name')).toEqual({ key: 'name', dir: 'asc' });
    expect(nextSort({ key: 'name', dir: 'asc' }, 'price', 'name')).toEqual({ key: 'price', dir: 'desc' });
    expect(nextSort({ key: 'price', dir: 'asc' }, 'name', 'name')).toEqual({ key: 'name', dir: 'asc' });
  });

  it('shows the direction on the active column only', () => {
    const cur = { key: 'price', dir: 'asc' as const };
    expect([sortLabel(cur, 'price', 'Price'), sortLabel(cur, 'name', 'Set')]).toEqual(['Price ↑', 'Set']);
    expect(sortLabel({ key: 'price', dir: 'desc' }, 'price', 'Price')).toBe('Price ↓');
  });
});
