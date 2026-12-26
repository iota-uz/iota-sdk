interface DateGroupHeaderProps {
    groupName: string;
    /** Kept for hosts that pass it; a plain list does not need a number. */
    count?: number;
}
export default function DateGroupHeader(props: DateGroupHeaderProps) {
    return <h3 class="bichat-section-label m-0 px-2.5 pb-1 pt-3">{props.groupName}</h3>;
}
