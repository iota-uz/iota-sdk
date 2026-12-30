import { describe, expect, it } from 'vitest';
import { formatNumber } from './format';
import { recordUrl } from './safeUrl';

describe('values of opened records', () => {
  it('links only to pages of the application', () => {
    // False green with a plain foreign address only: a browser drops the tab and the line break from the others.
    for (const outside of ['//outside.example', '/\\outside.example', '/\t/outside.example', '/\n/outside.example', '/\r/outside.example', 'https://outside.example', 'javascript:alert(1)'])
      expect(recordUrl(outside)).toBeUndefined();
    expect(recordUrl('/portfolio/policies/1?tab=a')).toBe('/portfolio/policies/1?tab=a');
  });

  it('shows every digit of a large sum', () => {
    // False green with a small sum: a JavaScript number rounds only above 2^53.
    expect(formatNumber('9007199254740993.07', 'ru', { minimumFractionDigits: 2 }).replace(/[\u00a0\u202f]/g, ' ')).toBe('9 007 199 254 740 993,07');
  });
});
