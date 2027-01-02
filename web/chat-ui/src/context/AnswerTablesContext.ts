import { createContext, onCleanup, useContext } from 'solid-js';
import type { RenderTableData } from '../types';
import type { CopiedTable } from '../utils/tableCopy';
export interface AnswerTable {
    table: () => RenderTableData;
    read: () => CopiedTable;
}
/** Tables of one answer, each as its card shows it now. Copying the answer reads them. */
export const AnswerTablesContext = createContext<Set<AnswerTable>>();
export function registerAnswerTable(entry: AnswerTable) {
    const tables = useContext(AnswerTablesContext);
    tables?.add(entry);
    onCleanup(() => tables?.delete(entry));
}
