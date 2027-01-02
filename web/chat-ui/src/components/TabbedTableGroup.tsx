import type { RenderTableData } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { InteractiveTableCard } from './InteractiveTableCard';
import { TabbedGroup } from './TabbedGroup';
export interface TabbedTableGroupProps {
    tables: RenderTableData[];
    onSendMessage?: (content: string) => void;
    sendDisabled?: boolean;
}
export function TabbedTableGroup(props: TabbedTableGroupProps) {
    const { t } = useTranslation();
    return (<TabbedGroup items={props.tables} label={(table, index) => table.title || `${t('BiChat.Table.QueryResults')} ${index + 1}`}>
      {(table, host) => <InteractiveTableCard table={table()} onSendMessage={props.onSendMessage} sendDisabled={props.sendDisabled} host={host}/>}
    </TabbedGroup>);
}
