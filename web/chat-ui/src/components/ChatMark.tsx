/** The assistant's mark: three bars of a chart. With `busy` they move, which reads as "counting". */
export function ChatMark(props: { size?: number; busy?: boolean }) {
    return (<svg class="bichat-mark" data-busy={props.busy ? 'true' : undefined} width={props.size ?? 16} height={props.size ?? 16} viewBox="0 0 16 16" aria-hidden="true">
      <rect x="1" y="6" width="4" height="9" rx="1.25"/>
      <rect x="6" y="1" width="4" height="14" rx="1.25"/>
      <rect x="11" y="9" width="4" height="6" rx="1.25"/>
    </svg>);
}
export default ChatMark;
