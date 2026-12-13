export interface Pack {
  id: number;
  setName: string;
  productType: string;
  marketPrice: number | null;
  quantity: number;
  cardsPerPack: number;
  /** The set's release date (YYYY-MM-DD), when the catalog knows it. */
  releasedAt?: string;
  /** "en", "ja", "de", … */
  language?: string;
}

export type CollectionSort = 'name' | 'price' | 'qty' | 'released';

export function computeSortedSets(
  allPacks: Pack[],
  key: CollectionSort,
  dir: 'asc' | 'desc',
): [string, Pack[]][] {
  if (key === 'name' || key === 'released') {
    const setMap = new Map<string, Pack[]>();
    for (const p of allPacks) {
      if (!setMap.has(p.setName)) setMap.set(p.setName, []);
      setMap.get(p.setName)!.push(p);
    }
    const sets = Array.from(setMap.entries());
    if (key === 'released') {
      // By release, a set's packs together; undated sets last either way, by name.
      const released = (ps: Pack[]) => ps.find(p => p.releasedAt)?.releasedAt ?? '';
      sets.sort(([an, a], [bn, b]) => {
        const ra = released(a), rb = released(b);
        if (!ra || !rb) return (ra ? 0 : 1) - (rb ? 0 : 1) || an.localeCompare(bn);
        return (dir === 'asc' ? ra.localeCompare(rb) : rb.localeCompare(ra)) || an.localeCompare(bn);
      });
    } else {
      sets.sort(([a], [b]) => dir === 'asc' ? a.localeCompare(b) : b.localeCompare(a));
    }
    // Non-empty packs first within each set
    sets.forEach(([, ps]) =>
      ps.sort((a, b) => (a.quantity === 0 ? 1 : 0) - (b.quantity === 0 ? 1 : 0))
    );
    return sets;
  }

  // Price / qty: each pack is its own card for true global ordering
  const fn = key === 'price'
    ? (p: Pack) => p.marketPrice ?? 0
    : (p: Pack) => p.quantity;

  return [...allPacks]
    .sort((a, b) => {
      const diff = fn(a) - fn(b);
      return dir === 'asc' ? diff : -diff;
    })
    .map(p => [String(p.id), [p]]);
}
