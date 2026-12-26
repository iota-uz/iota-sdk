import { describe, expect, it } from 'vitest';
import { safeImageUrl, safeUrl } from './safeUrl';

describe('safeUrl', () => {
  it('passes web, relative and blob addresses', () => {
    for (const url of ['https://example.com/a?b=1', '/files/report.xlsx', 'blob:http://localhost/1'])
      expect(safeUrl(url)).toBe(url);
  });

  it('drops schemes that run or embed code', () => {
    for (const url of ['javascript:alert(1)', ' JavaScript:alert(1)', 'java\nscript:alert(1)', 'data:text/html,<script>', 'vbscript:x', '', null, undefined])
      expect(safeUrl(url)).toBeUndefined();
  });

  it('allows inline data only for images', () => {
    expect(safeImageUrl('data:image/png;base64,AA')).toBe('data:image/png;base64,AA');
    expect(safeImageUrl('data:text/html,x')).toBeUndefined();
    expect(safeImageUrl('data:image/svg+xml,<svg onload="x"/>')).toBeUndefined();
  });
});
