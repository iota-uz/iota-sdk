import { describe, expect, it } from 'vitest';
import type { ChartData } from '../types';
import { chartModel, compactNumber, scaleAboveLabels } from './chartOptions';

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
});
