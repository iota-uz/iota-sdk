import { For, Show } from 'solid-js';
interface TabBarProps {
    tabs: Array<{
        id: string;
        label: string;
    }>;
    activeTab: string;
    onTabChange: (tabId: string) => void;
}
export function TabBar(props: TabBarProps) {
    let list: HTMLDivElement | undefined;
    const onKeyDown = (event: KeyboardEvent) => {
        const last = props.tabs.length - 1;
        const current = props.tabs.findIndex((tab) => tab.id === props.activeTab);
        const next = ({ ArrowRight: current === last ? 0 : current + 1, ArrowLeft: current <= 0 ? last : current - 1, Home: 0, End: last } as Record<string, number>)[event.key];
        if (next === undefined)
            return;
        event.preventDefault();
        props.onTabChange(props.tabs[next].id);
        list?.querySelectorAll<HTMLElement>('[role="tab"]')[next]?.focus();
    };
    return (<Show when={props.tabs.length > 0}>
      <div ref={list} class="bichat-tabs" role="tablist" onKeyDown={onKeyDown}>
        <For each={props.tabs}>{(tab) => (<button type="button" id={tab.id} role="tab" aria-selected={props.activeTab === tab.id} aria-controls={`${tab.id}-panel`} tabIndex={props.activeTab === tab.id ? 0 : -1} onClick={() => props.onTabChange(tab.id)} class="bichat-tab" title={tab.label}><span class="block max-w-60 truncate">{tab.label}</span></button>)}</For>
      </div>
    </Show>);
}
export default TabBar;
