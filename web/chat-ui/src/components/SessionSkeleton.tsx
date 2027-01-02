import { Index } from 'solid-js';
interface SessionSkeletonProps {
    count?: number;
}
const WIDTHS = ['78%', '54%', '86%', '62%', '70%'];
export default function SessionSkeleton(props: SessionSkeletonProps) {
    return (<div class="space-y-4 px-2.5 py-3" aria-hidden="true">
      <Index each={Array.from({ length: props.count ?? 5 })}>{(_, index) => <div class="bichat-skeleton h-3.5" style={{ width: WIDTHS[index % WIDTHS.length] }}/>}</Index>
    </div>);
}
