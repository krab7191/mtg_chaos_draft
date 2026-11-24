// Sort buttons shared by the collection, weights and pack-selector lists.

export type SortDir = 'asc' | 'desc';

/** The sort after clicking a column: the same column flips direction; a new
 *  one starts A–Z for names and highest first for numbers. */
export function nextSort<K extends string>(current: { key: K; dir: SortDir }, key: K, nameKey: K): { key: K; dir: SortDir } {
  if (current.key === key) return { key, dir: current.dir === 'asc' ? 'desc' : 'asc' };
  return { key, dir: key === nameKey ? 'asc' : 'desc' };
}

/** A sort button's text: the active column shows its direction. */
export function sortLabel<K extends string>(current: { key: K; dir: SortDir }, key: K, label: string): string {
  if (current.key !== key) return label;
  return label + (current.dir === 'asc' ? ' ↑' : ' ↓');
}
