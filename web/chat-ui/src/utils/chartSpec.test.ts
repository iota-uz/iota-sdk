import { describe, expect, it } from 'vitest';
import { parseChartDataFromSpec, parseChartDataFromJsonString } from './chartSpec';

describe('chartSpec parsing', () => {
  it('parses apex options passed at top level', () => {
    const parsed = parseChartDataFromSpec({
      chart: { type: 'bar', height: 360 },
      title: { text: 'Top regions' },
      series: [{ name: 'Premium', data: [1040014964, 576000, 320000] }],
      xaxis: { categories: ['Tashkent', 'Region 2', 'Region 3'] },
      colors: ['#2563EB'],
    });

    expect(parsed).toMatchObject({
      chartType: 'bar',
      title: 'Top regions',
      series: [{ name: 'Premium', data: [1040014964, 576000, 320000] }],
      labels: ['Tashkent', 'Region 2', 'Region 3'],
      colors: ['#2563EB'],
      height: 360,
    });
    expect(parsed?.options).toBeDefined();
  });

  it('parses apex options wrapped under options key', () => {
    const parsed = parseChartDataFromJsonString(
      JSON.stringify({
        options: {
          chart: { type: 'line' },
          title: { text: 'Monthly trend' },
          series: [{ name: 'Sales', data: [10, 20, 30] }],
          xaxis: { categories: ['Jan', 'Feb', 'Mar'] },
        },
      })
    );

    expect(parsed).toMatchObject({
      chartType: 'line',
      title: 'Monthly trend',
      series: [{ name: 'Sales', data: [10, 20, 30] }],
      labels: ['Jan', 'Feb', 'Mar'],
      colors: undefined,
      height: undefined,
    });
    expect(parsed?.options).toBeDefined();
  });

  it('preserves logarithmic y-axis hint from apex options', () => {
    const parsed = parseChartDataFromSpec({
      chart: { type: 'bar' },
      title: { text: 'Spread' },
      series: [{ name: 'S', data: [1, 10000] }],
      yaxis: { logarithmic: true },
    });

    expect(parsed).toMatchObject({
      chartType: 'bar',
      logarithmic: true,
    });
  });

  it('labels daily timestamps with their own days and keeps the time of hourly ones', () => {
    const spec = (times: number[]) => parseChartDataFromSpec({ chart: { type: 'line' }, title: { text: 'T' }, series: [{ name: 'S', data: times.map((x) => ({ x, y: 1 })) }], xaxis: { type: 'datetime' } });
    expect(spec([Date.UTC(2026, 0, 1), Date.UTC(2026, 0, 2)])?.labels).toEqual(['2026-01-01', '2026-01-02']);
    expect(spec([new Date(2026, 0, 1, 9, 30).getTime(), new Date(2026, 0, 1, 10, 30).getTime()])?.labels).toEqual(['2026-01-01 09:30', '2026-01-01 10:30']);
  });
});
