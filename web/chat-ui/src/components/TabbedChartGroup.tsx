import type { ChartData } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { ChartCard } from './ChartCard';
import { TabbedGroup } from './TabbedGroup';
export interface TabbedChartGroupProps {
    charts: ChartData[];
}
export function TabbedChartGroup(props: TabbedChartGroupProps) {
    const { t } = useTranslation();
    return (<TabbedGroup items={props.charts} label={(chart, index) => chart.title || `${t('BiChat.Chart.Title')} ${index + 1}`}>
      {(chart, host) => <ChartCard chartData={chart()} host={host}/>}
    </TabbedGroup>);
}
