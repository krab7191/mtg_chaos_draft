import { describe, it, expect } from 'vitest';
import { LANGUAGES, costsNote, confirmedNote, catalogAge, discountText, listingName, filterOffers, applyFilters, kindShown, checkedAgo, languagesIn, groupByPack, NO_FILTERS, searchQuery, searchLinks, daveAndAdamsSet, cardmarketSlug, languageLabel, chanceText, ratioText, type StoreOffer } from './deals';

const offer = (over: Partial<StoreOffer> = {}): StoreOffer => ({
  store: 'Collector Store', url: 'https://x/p', mtgstocksId: 1, title: 'Prophecy Booster Pack', price: 40, available: true,
  seenAt: '2026-11-19T00:00:00Z', setName: 'Prophecy', productType: 'Booster Pack', releasedAt: '2000-06-05',
  marketPrice: 56, discount: 0.29, isDeal: true, ...over, delivered: over.delivered ?? over.price ?? 40,
});

describe('deals', () => {
  it('filters to deals, in stock, or everything', () => {
    const all = [offer(), offer({ url: 'b', isDeal: false }), offer({ url: 'c', isDeal: false, available: false })];
    expect(filterOffers(all, 'deals').map(o => o.url)).toEqual(['https://x/p']);
    expect(filterOffers(all, 'instock').map(o => o.url)).toEqual(['https://x/p', 'b']);
    expect(filterOffers(all, 'all')).toHaveLength(3);
  });

  it('searches other stores for the pack by name', () => {
    expect(searchQuery('Prophecy', 'Booster Pack')).toBe('Prophecy Booster Pack');
    expect(searchQuery('Kaldheim', 'Set Booster')).toBe('Kaldheim Set Booster');
    const links = searchLinks('Shards of Alara', 'Booster Pack');
    expect(links.map(l => l.store)).toContain('eBay');
    expect(links.every(l => l.url.startsWith('https://'))).toBe(true);
    // Every store searches for the pack, except those whose search doesn't work: Dave & Adam's
    // (filtered by set), Miniature Market and Magic Omens (their Magic sections).
    expect(links.filter(l => !l.url.includes('Shards%20of%20Alara%20Booster%20Pack')).map(l => l.store))
      .toEqual(['Miniature Market (all MTG packs, in stock)', "Dave & Adam's", 'Magic Omens (EU, all MTG)', 'Star City Games', 'Cardmarket (EU)']);
    expect(searchLinks("Dragon's Maze", 'Booster Pack').find(l => l.store === 'Star City Games')!.url)
      .toBe('https://starcitygames.com/mtg/dragons-maze/sealed/');
    expect(searchLinks('Fallen Empires', 'Booster Pack').find(l => l.store === 'ABU Games')!.url)
      .toBe('https://abugames.com/magic-the-gathering/packs?search=Fallen%20Empires%20Booster%20Pack');
    expect(searchLinks("Dragon's Maze", 'Booster Pack').find(l => l.store === 'Cardmarket (EU)')!.url)
      .toBe('https://www.cardmarket.com/en/Magic/Products/Boosters/Dragon-s-Maze-Booster'); // the user's real link
    expect(links.find(l => l.store === "Dave & Adam's")!.url)
      .toBe('https://www.dacardworld.com/gaming/booster-boxes-from-the-magic-the-gathering-tcg?set=Shards%20of%20Alara');
    // eBay: new condition, Buy It Now only.
    expect(links.find(l => l.store === 'eBay')!.url).toContain('LH_BIN=1');
  });

  it('notes stores whose shipping only pays off for several packs', () => {
    const links = searchLinks('Prophecy', 'Booster Pack');
    const gt = links.find(l => l.store === 'Galactic Toys')!;
    expect(gt.url).toBe('https://galactictoys.com/search?q=Prophecy%20Booster%20Pack');
    expect(gt.note).toContain('only worth it for several packs');
    expect(links.find(l => l.store === 'Hareruya')!.note).toContain('Japan');
    expect(links.find(l => l.store === 'Card Kingdom')!.note).toBeUndefined();
  });

  it("links TCGplayer's product page when known", () => {
    const tcg = (u?: string) => searchLinks("Dragon's Maze", 'Booster Pack', u).find(l => l.store === 'TCGplayer')!.url;
    expect(tcg('https://www.tcgplayer.com/product/67752/magic-dragons-maze-dragons-maze-booster-pack'))
      .toBe('https://www.tcgplayer.com/product/67752/magic-dragons-maze-dragons-maze-booster-pack?Language=English');
    expect(tcg()).toContain('/search/magic/product?q=Dragon');
  });

  it('words pull chances and price-to-contents ratios', () => {
    expect(chanceText(1 / 55)).toBe('1 in 55 packs');
    expect(chanceText(0.75)).toBe('0.8 per pack');
    expect(chanceText(5)).toBe('5 per pack');
    expect(ratioText(13.7)).toBe('the price is 13.7× what the cards inside that sell are worth');
    expect(ratioText(1)).toBe('about what the cards inside that sell are worth');
    expect(ratioText(0.5)).toBe('the cards inside that sell are worth 2.0× the price');
  });

  it('filters by language, max price and above-market, and lists languages English first', () => {
    const all = [offer(), offer({ url: 'b', language: 'it', price: 30, discount: -0.2 }), offer({ url: 'c', language: 'ja', price: 8 })];
    expect(applyFilters(all, NO_FILTERS).map(o => o.url)).toEqual(['https://x/p', 'c']);
    expect(applyFilters(all, { ...NO_FILTERS, showOver: true }).map(o => o.url)).toEqual(['https://x/p', 'b', 'c']);
    expect(applyFilters(all, { ...NO_FILTERS, languages: ['ja'] }).map(o => o.url)).toEqual(['c']);
    expect(applyFilters(all, { ...NO_FILTERS, maxPrice: 10 }).map(o => o.url)).toEqual(['c']);
    expect(languagesIn([offer({ language: 'ja' }), offer({ language: 'de' }), offer({ language: undefined })])).toEqual(['en', 'de', 'ja']);
  });

  it('says how fresh a listing is', () => {
    const now = new Date('2026-11-19T12:00:00Z');
    expect(checkedAgo('2026-11-19T11:20:00Z', now)).toBe('checked 40 min ago');
    expect(checkedAgo('2026-11-19T09:00:00Z', now)).toBe('checked 3 h ago');
    expect(checkedAgo('2026-11-15T12:00:00Z', now)).toBe('checked 4 days ago');
    expect(checkedAgo('not a date', now)).toBe('');
  });

  it('groups listings by pack, best first', () => {
    const g = groupByPack([offer({ url: 'a' }), offer({ url: 'b', mtgstocksId: 2 }), offer({ url: 'c' })]);
    expect(g.map(x => [x.best.url, x.others.map(o => o.url)])).toEqual([['a', ['c']], ['b', []]]);
  });

  it('labels foreign-language packs', () => {
    expect(languageLabel(undefined)).toBeNull();
    expect(languageLabel('en')).toBeNull();
    expect(languageLabel('ja')).toBe('Japanese');
    expect(languageLabel('other')).toBe('Foreign');
    expect(languageLabel('xx')).toBe('XX');
  });

  it('builds Cardmarket booster page names', () => {
    expect(cardmarketSlug("Dragon's Maze", 'Booster Pack')).toBe('Dragon-s-Maze-Booster');
    expect(cardmarketSlug('Bloomburrow', 'Play Booster')).toBe('Bloomburrow-Play-Booster');
    expect(cardmarketSlug('Duskmourn: House of Horror', 'Collector Booster')).toBe('Duskmourn-House-of-Horror-Collector-Booster');
  });

  it("uses Dave & Adam's spelling of set names", () => {
    expect(daveAndAdamsSet('Ikoria: Lair of Behemoths')).toBe('Ikoria Lair of Behemoths');
    expect(daveAndAdamsSet('Core Set 2020')).toBe('Magic 2020');
    expect(daveAndAdamsSet('Magic 2014 (M14)')).toBe('Magic 2014');
    expect(daveAndAdamsSet('Universes Beyond: Final Fantasy')).toBe('Final Fantasy');
    expect(daveAndAdamsSet('The Lord of the Rings: Tales of Middle-earth')).toBe('The Lord of the Rings');
    expect(daveAndAdamsSet('Innistrad: Crimson Vow')).toBe('Innistrad: Crimson Vow'); // same name: unchanged
  });

  it('words chances and ratios on the right side of each limit', () => {
    expect(chanceText(0.5)).toBe('0.5 per pack');
    expect(chanceText(2)).toBe('2 per pack');
    expect(ratioText(1.2)).toBe('the price is 1.2× what the cards inside that sell are worth');
    expect(ratioText(1.19)).toBe('about what the cards inside that sell are worth');
    expect(ratioText(0.8)).toBe('about what the cards inside that sell are worth');
    expect(ratioText(0.79)).toBe('the cards inside that sell are worth 1.3× the price');
  });

  it('includes a listing at exactly the max price', () => {
    expect(applyFilters([offer({ price: 8 })], { ...NO_FILTERS, maxPrice: 8 })).toHaveLength(1);
  });

  it('orders languages English first, then by name (unknown codes by code)', () => {
    const langs = ['ko', 'xx', 'fr', 'en', 'de', 'zh'].map(language => offer({ language }));
    expect(languagesIn(langs)).toEqual(['en', 'zh', 'fr', 'de', 'ko', 'xx']);
    expect(LANGUAGES).toEqual({
      en: 'English', ja: 'Japanese', de: 'German', fr: 'French', it: 'Italian', es: 'Spanish',
      pt: 'Portuguese', zh: 'Chinese', ko: 'Korean', ru: 'Russian', other: 'Foreign',
    });
  });

  it('switches freshness units at 60 minutes and 48 hours', () => {
    const now = new Date('2026-11-19T12:00:00Z');
    const ago = (min: number) => new Date(now.getTime() - min * 60_000).toISOString();
    expect(checkedAgo(ago(59), now)).toBe('checked 59 min ago');
    expect(checkedAgo(ago(60), now)).toBe('checked 1 h ago');
    expect(checkedAgo(ago(48 * 60 - 1), now)).toBe('checked 48 h ago');
    expect(checkedAgo(ago(48 * 60), now)).toBe('checked 2 days ago');
  });

  it('lists every store to search, with its caveat', () => {
    expect(searchLinks('Prophecy', 'Booster Pack').map(l => [l.store, l.note ?? ''])).toEqual([
      ['TCGplayer', ''], ['Card Kingdom', ''], ['eBay', ''], ['Troll and Toad', ''],
      ['Miniature Market (all MTG packs, in stock)', ''], ["Dave & Adam's", ''],
      ['Magic Omens (EU, all MTG)', 'Ships from Europe: only worth it for a bigger order'],
      ['Galactic Toys', 'Shipping is $8+ per order: only worth it for several packs'],
      ['Collector Store', ''], ['Star City Games', ''], ['ABU Games', ''], ['CoolStuffInc', ''],
      ['Hareruya', 'Ships from Japan: only worth it for a bigger order'],
      ['Cardmarket (EU)', 'Ships from Europe: only worth it for a bigger order'],
    ]);
  });

  it("maps every set name Dave & Adam's spells differently, and only whole names", () => {
    expect(['Alpha Edition', 'Kamigawa: Neon Dynasty', 'Theros: Beyond Death', "Marvel's Spider-Man"].map(daveAndAdamsSet))
      .toEqual(['Alpha', 'Kamigawa Neon Dynasty', 'Theros Beyond Death', 'Spider-Man']);
    for (const name of ['Core Set 2020 Promos', 'The Core Set 2020', 'Magic 2010 (M10) Promos', 'Into the Universes Beyond: X']) {
      expect(daveAndAdamsSet(name)).toBe(name);
    }
  });

  it('builds page names without doubled or dangling hyphens', () => {
    const scg = (set: string) => searchLinks(set, 'Booster Pack').find(l => l.store === 'Star City Games')!.url;
    expect(scg('Strixhaven: School of Mages')).toBe('https://starcitygames.com/mtg/strixhaven-school-of-mages/sealed/');
    expect(scg('Magic 2010 (M10)')).toBe('https://starcitygames.com/mtg/magic-2010-m10/sealed/');
    expect(cardmarketSlug("'Til Death", 'Booster Pack')).toBe('Til-Death-Booster');
  });

  it('words a listing against market', () => {
    expect([0.123, 0.004, 0, -0.004, -0.05].map(discountText)).toEqual(['12% under', '0% under', 'at market', '0% over', '5% over']);
  });

  it("uses the store's own name for a listing, minus CardTrader's extras", () => {
    const base = { setName: 'Prophecy', productType: 'Booster Pack' };
    expect(listingName({ ...base, title: 'Magic the Gathering: Prophecy Booster · English · ships from US' })).toBe('Prophecy Booster');
    expect(listingName({ ...base, title: 'MAGIC THE GATHERING:Prophecy Pack' })).toBe('Prophecy Pack');
    expect(listingName({ ...base, title: 'Prophecy - Magic the Gathering: Booster' })).toBe('Prophecy - Magic the Gathering: Booster');
    expect(listingName({ ...base, title: '' })).toBe('Prophecy Booster Pack');
  });

  it("says how old the price catalog is, in the unit that reads best", () => {
    const now = new Date('2026-11-24T12:00:00Z');
    const ago = (min: number) => new Date(now.getTime() - min * 60_000).toISOString();
    expect([0, 59, 60, 47 * 60, 48 * 60, 72 * 60].map(m => catalogAge(ago(m), now)))
      .toEqual(['1 min ago', '59 min ago', '1 h ago', '47 h ago', '2 days ago', '3 days ago']);
  });

  it('words confirmed store costs', () => {
    const ck = { shippingPerOrder: 9.07, packsPerOrder: 3, taxRate: 0.075 };
    expect(costsNote(ck)).toBe('$9.07 shipping per 3 packs + 7.5% sales tax');
    expect(costsNote({ shippingPerOrder: 4, packsPerOrder: 1, taxRate: 0.0475 })).toBe('$4.00 shipping a pack + 4.75% sales tax');
    expect(costsNote({ shippingPerOrder: 9.07, packsPerOrder: 3, taxRate: 0.075, shippingPerBox: 13.23 })).toBe('$9.07 shipping per 3 packs ($13.23 a box) + 7.5% sales tax');
    expect(confirmedNote({})).toBeNull();
    expect(confirmedNote({ 'Card Kingdom': ck, Alpha: ck })).toBe(
      'Alpha prices include shipping & tax ($9.07 shipping per 3 packs + 7.5% sales tax); Card Kingdom prices include shipping & tax ($9.07 shipping per 3 packs + 7.5% sales tax).');
  });

  it('applies the max price to what a pack costs delivered', () => {
    const ck = offer({ store: 'Card Kingdom', price: 6.49, delivered: 10.23, costsIncluded: true });
    expect(applyFilters([ck], { ...NO_FILTERS, maxPrice: 10 })).toHaveLength(0);
    expect(applyFilters([ck], { ...NO_FILTERS, maxPrice: 10.23 })).toHaveLength(1);
  });

  it('applies the max price to a box per pack', () => {
    const box = offer({ price: 300, delivered: 332.25, packsPerBox: 12 }); // $27.69 a pack
    expect(applyFilters([box], { ...NO_FILTERS, maxPrice: 27 })).toHaveLength(0);
    expect(applyFilters([box], { ...NO_FILTERS, maxPrice: 28 })).toHaveLength(1);
  });
});

describe('hiding packs', () => {
  const p = (over = {}) => ({ setName: 'Set A', productType: 'Play Booster', ...over });
  it('leaves out set and pack types with 5 or more in the collection, only when asked', () => {
    const f = { ...NO_FILTERS, hideOwned: true };
    expect([undefined, 0, 4, 5, 20].map(stock => kindShown(p({ stock }), f))).toEqual([true, true, true, false, false]);
    expect(kindShown(p({ stock: 20 }), NO_FILTERS)).toBe(true);
  });
  it('leaves out Jumpstart, also the Jumpstart sets with plain boosters, only when asked', () => {
    const js = [p({ productType: 'Jumpstart Booster' }), p({ productType: 'Jumpstart Booster Box' }), p({ setName: 'Jumpstart 2022', productType: 'Booster Pack' })];
    const f = { ...NO_FILTERS, hideJumpstart: true };
    expect(js.map(x => kindShown(x, f))).toEqual([false, false, false]);
    expect(js.map(x => kindShown(x, NO_FILTERS))).toEqual([true, true, true]);
    expect(kindShown(p({ stock: 20 }), f)).toBe(true);
  });
  it('applies to store listings', () => {
    const all = [offer({ url: 'a', stock: 5 }), offer({ url: 'b', stock: 4 }), offer({ url: 'c', productType: 'Jumpstart Booster' })];
    expect(applyFilters(all, { ...NO_FILTERS, hideOwned: true, hideJumpstart: true }).map(o => o.url)).toEqual(['b']);
  });
});
