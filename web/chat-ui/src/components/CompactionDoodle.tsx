interface CompactionDoodleProps {
    title: string;
    subtitle: string;
}
export function CompactionDoodle(props: CompactionDoodleProps) {
    return (<div class="flex flex-wrap items-center gap-x-2 gap-y-0.5 py-1 bichat-label" role="status" aria-live="polite">
      <span class="bichat-spinner bichat-text-3" aria-hidden="true"/>
      <span class="font-medium bichat-text">{props.title}</span>
      <span class="bichat-text-3">· {props.subtitle}</span>
    </div>);
}
export default CompactionDoodle;
