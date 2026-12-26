/** Several results behind tabs. Every panel stays mounted, so switching keeps its search, sorting and zoom. */
import { type JSX, Index, createMemo, createSignal, createUniqueId } from 'solid-js';
import { Expandable } from './Expandable';
import { TabBar } from './TabBar';
export interface TabbedGroupHost {
    onToggleFullscreen: () => void;
    isFullscreen: boolean;
}
interface TabbedGroupProps<T> {
    items: T[];
    label: (item: T, index: number) => string;
    children: (item: () => T, host: TabbedGroupHost) => JSX.Element;
}
export function TabbedGroup<T>(props: TabbedGroupProps<T>) {
    const group = createUniqueId();
    const [selected, setSelected] = createSignal(0);
    const [expanded, setExpanded] = createSignal(false);
    const active = () => Math.min(selected(), props.items.length - 1);
    const tabs = createMemo(() => props.items.map((item, index) => ({ id: `${group}-${index}`, label: props.label(item, index) })));
    const host: TabbedGroupHost = { onToggleFullscreen: () => setExpanded((value) => !value), get isFullscreen() { return expanded(); } };
    return (<Expandable expanded={expanded()} title={tabs()[active()]?.label ?? ''} onCollapse={() => setExpanded(false)}>
      <section class={expanded() ? 'flex min-h-0 flex-1 flex-col' : 'bichat-card w-full min-w-0 overflow-hidden'}>
        <TabBar tabs={tabs()} activeTab={`${group}-${active()}`} onTabChange={(id) => setSelected(tabs().findIndex((tab) => tab.id === id))}/>
        <Index each={props.items}>{(item, index) => (<div id={`${group}-${index}-panel`} role="tabpanel" aria-labelledby={`${group}-${index}`} hidden={index !== active()} class={index === active() && expanded() ? 'flex min-h-0 flex-1 flex-col' : ''}>{props.children(item, host)}</div>)}</Index>
      </section>
    </Expandable>);
}
