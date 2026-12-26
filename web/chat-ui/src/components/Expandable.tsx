import { type JSX, Show, children } from 'solid-js';
import { FullscreenOverlay } from './FullscreenOverlay';
import { useTranslation } from '../hooks/useTranslation';
interface ExpandableProps {
    expanded: boolean;
    title: string;
    onCollapse: () => void;
    children: JSX.Element;
}
/** Moves its content into a full-window overlay and back. The nodes move, so their state survives. */
export function Expandable(props: ExpandableProps) {
    const { t } = useTranslation();
    const content = children(() => props.children);
    return (<Show when={props.expanded} fallback={content()}>
      <FullscreenOverlay title={props.title} onClose={props.onCollapse} closeLabel={t('BiChat.DataTable.Collapse')}>{content()}</FullscreenOverlay>
    </Show>);
}
