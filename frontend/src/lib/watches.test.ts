import { describe, it, expect } from 'vitest';
import { watched, seedWatched, markWatched } from './watches.svelte';

describe('watched packs', () => {
  it('seeds from the server and follows ticks', () => {
    seedWatched([3, 5]);
    expect([...watched].sort()).toEqual([3, 5]);
    markWatched(7, true);
    markWatched(3, false);
    expect([...watched].sort()).toEqual([5, 7]);
  });
});
