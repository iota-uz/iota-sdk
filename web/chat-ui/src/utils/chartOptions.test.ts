import { describe, expect, it } from 'vitest';
import type { ChartData } from '../types';
import { chartModel, compactNumber, pointText, scaleAboveLabels, scaleBesideLabels } from './chartOptions';

const chart = (data: Partial<ChartData>): ChartData => ({ chartType: 'bar', title: 'Chart', series: [{ name: 'A', data: [1, 2] }], labels: ['a', 'b'], ...data }) as ChartData;

describe('chart model', () => {
  it('folds the smallest slices of a long pie into one', () => {
    const values = [100, 90, 80, 70, 60, 50, 40, 3, 2, 1];
    const model = chartModel(chart({ chartType: 'donut', series: [{ name: 'A', data: values }], labels: values.map((_, index) => `s${index}`) }), 'ru', 'Прочее');
    expect(model.labels).toEqual(['s0', 's1', 's2', 's3', 's4', 's5', 's6', 'Прочее']);
    expect(model.series[0].data.at(-1)).toBe(6);
  });

  it('turns bars with long names on their side', () => {
    expect(chartModel(chart({ labels: ['Ташкентский областной филиал', 'Нукус'] }), 'ru', '').horizontal).toBe(true);
    expect(chartModel(chart({}), 'ru', '').horizontal).toBe(false);
  });

  it('leaves room above the tallest bar and keeps round steps', () => {
    expect(scaleAboveLabels([8000, 8000])).toEqual({ min: 0, max: 10000, tickAmount: 5 });
    expect(scaleAboveLabels([0.21, 0.5])).toEqual({ min: 0, max: 0.6, tickAmount: 3 });
    expect(scaleAboveLabels([-5, 10])).toBeUndefined();
    expect(scaleAboveLabels([0, 0])).toBeUndefined();
  });

  it('shortens large values in the language of the interface', () => {
    expect(compactNumber(11_300_000_000, 'ru').replace(/\s/g, ' ')).toBe('11,3 млрд');
    expect(compactNumber(950, 'ru')).toBe('950');
  });

  it('writes Uzbek scales in words even where the browser has no Uzbek data', () => {
    // False green: Node knows Uzbek, a browser may not, so the exact text is compared and not Intl's own answer.
    const text = (value: number, locale: string) => compactNumber(value, locale).replace(/\s/g, ' ');
    expect([4_218_450_300, 842_115_900, 12_300, 3e12].map((value) => text(value, 'uz'))).toEqual(['4,2 mlrd', '842,1 mln', '12,3 ming', '3 trln']);
    expect([4_218_450_300, 12_300].map((value) => text(value, 'oz'))).toEqual(['4,2 млрд', '12,3 минг']);
    expect(text(4_218_450_300, 'en')).toBe('4.2bn');
  });

  it('picks the Uzbek script whatever the case of the locale', () => {
    // False green: Cyrillic must still be chosen when it is asked for.
    const text = (locale: string) => compactNumber(12_300, locale).replace(/\s/g, ' ');
    expect(['uz', 'uz-UZ', 'UZ-uz', 'uz-Latn-UZ'].map(text)).toEqual(Array(4).fill('12,3 ming'));
    expect(['oz', 'uz-Cyrl', 'uz-Cyrl-UZ', 'uz-cyrl-uz'].map(text)).toEqual(Array(4).fill('12,3 минг'));
  });

  it('gives lying bars few marks and room for the label', () => {
    // False green: with a wide plot any scale has room, so a phone-sized one is checked in pixels.
    const format = (value: number) => compactNumber(value, 'ru');
    for (const [values, width] of [[[8000, 8000], 130], [[4.2e9, 9.6e7], 110], [[4.5e8, -1.2e8], 300], [[-5, -7], 200], [[8000, 8000], 700]] as Array<[number[], number]>) {
      const scale = scaleBesideLabels(values, width, 50, format)!;
      const pixels = (from: number, to: number) => (to - from) / (scale.max - scale.min) * width;
      if (Math.max(...values) > 0) expect(pixels(Math.max(...values), scale.max)).toBeGreaterThanOrEqual(58);
      if (Math.min(...values) < 0) expect(pixels(scale.min, Math.min(...values))).toBeGreaterThanOrEqual(58);
      const marks = Array.from({ length: scale.tickAmount + 1 }, (_, index) => format(scale.min + (scale.max - scale.min) / scale.tickAmount * index));
      if (scale.tickAmount > 1) expect(width / scale.tickAmount).toBeGreaterThan(Math.max(...marks.map((mark) => mark.length)) * 6 + 8);
      expect(scale.tickAmount).toBeLessThanOrEqual(5);
    }
    expect(scaleBesideLabels([0, 0], 300, 50, format)).toBeUndefined();
    // Too narrow for a label on each side, and for the marks as well.
    expect(scaleBesideLabels([4.5e8, -1.2e8], 110, 50, format)).toBeUndefined();
    expect(scaleBesideLabels([4.5e8, -1.2e8], 80, 0, format)).toBeUndefined();
  });

  it('writes no value as no value', () => {
    // False green: Number(null) is 0, so a real zero must still read as zero.
    const words = [null, undefined, NaN, 'n/a', 0, 5].map((value) => pointText(value, String, '—'));
    expect(words).toEqual(['—', '—', '—', '—', '0', '5']);
  });
});
