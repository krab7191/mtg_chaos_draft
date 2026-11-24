import { describe, it, expect } from 'vitest';
import { render } from '../tests/svelte';
import Spinner from './Spinner.svelte';

describe('Spinner', () => {
  it('says what is loading, "Loading…" by default', () => {
    expect(render(Spinner, {}).container.textContent).toContain('Loading…');
    expect(render(Spinner, { props: { label: 'Checking prices…' } }).container.textContent).toContain('Checking prices…');
  });
});
