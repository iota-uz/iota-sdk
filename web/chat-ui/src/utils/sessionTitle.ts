const untitledSession = 'Untitled Session';
const untitledSessionKey = 'BiChat.Chat.UntitledSession';

export function sessionTitle(title: string | null | undefined, t: (key: string) => string): string {
    if (title !== untitledSession) return title ?? '';
    const label = t(untitledSessionKey);
    return label === untitledSessionKey ? untitledSession : label;
}
