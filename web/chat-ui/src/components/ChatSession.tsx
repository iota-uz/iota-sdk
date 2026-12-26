/** A whole chat: header, conversation or welcome screen, composer and artifacts. */
import { type JSX, Show, children, createEffect, createMemo, createSignal, mergeProps, on, onCleanup, onMount, splitProps } from 'solid-js';
import { ShareNetwork, Sidebar as SidebarIcon } from '../icons';
import { ChatSessionProvider, useChatSession, useChatMessaging, useChatInput } from '../context/ChatContext';
import type { ChatDataSource, ConversationTurn, SessionUser } from '../types';
import type { RateLimiter } from '../utils/RateLimiter';
import { ChatHeader } from './ChatHeader';
import { MessageList, MessageListSkeleton } from './MessageList';
import { MessageInput, type MessageInputRef } from './MessageInput';
import CompactionDoodle from './CompactionDoodle';
import WelcomeContent, { type WelcomePrompt } from './WelcomeContent';
import { AnswerNotificationOffer } from './AnswerNotificationOffer';
import { useAnswerSignals } from '../context/AnswerSignalsContext';
import ArchiveBanner from './ArchiveBanner';
import { useTranslation } from '../hooks/useTranslation';
import { announceSessionsUpdated } from '../hooks/useSidebarSessions';
import { ArtifactsDock } from './ArtifactsDock';
import { SessionMembersModal } from './SessionMembersModal';
import { ConfirmModal } from './ConfirmModal';
import { FigureRecordsProvider } from './FigureRecordsDrawer';
import Alert from './Alert';
import { StreamError } from './StreamError';
import { isOpenQuestionStatus } from '../machine/hitlLifecycle';
import { readStored, writeStored } from '../utils/localStorage';
interface ChatSessionProps {
    dataSource: ChatDataSource;
    sessionId?: string;
    /** Optional rate limiter to throttle sendMessage */
    rateLimiter?: RateLimiter;
    /**
     * Called when a new session is created (e.g. on first message in a "new
     * chat"). Use this to navigate your SPA router to the new session URL.
     */
    onSessionCreated?: (sessionId: string) => void;
    /** Alias for isReadOnly (preferred) */
    readOnly?: boolean;
    isReadOnly?: boolean;
    /** Custom render function for user turns */
    renderUserTurn?: (turn: ConversationTurn) => JSX.Element;
    /** Custom render function for assistant turns */
    renderAssistantTurn?: (turn: ConversationTurn) => JSX.Element;
    className?: string;
    /** Custom content to display as header */
    headerSlot?: JSX.Element;
    /** Custom welcome screen component (replaces default WelcomeContent) */
    welcomeSlot?: JSX.Element;
    /** Texts of the default welcome screen: a personal greeting, questions for the reader's role. */
    welcome?: {
        title?: string;
        description?: string;
        prompts?: WelcomePrompt[];
    };
    /**
     * Host-owned durable content rendered as part of the scrollable conversation
     * history after persisted turns (for example, a workflow or task artifact).
     */
    historyArtifactSlot?: JSX.Element;
    /** Custom logo for the header */
    logoSlot?: JSX.Element;
    /** Custom action buttons for the header */
    actionsSlot?: JSX.Element;
    /** Custom content rendered above the message input (e.g., model selector) */
    inputHeaderSlot?: JSX.Element;
    /** Callback when user navigates back */
    onBack?: () => void;
    /** Custom verbs for the typing indicator (e.g. ['Thinking', 'Analyzing', ...]) */
    thinkingVerbs?: string[];
    /** Callback invoked after an archived session is restored (e.g. to navigate or refresh) */
    onSessionRestored?: (sessionId: string) => void;
    /** Enables the built-in right-side artifacts panel for persisted session artifacts */
    showArtifactsPanel?: boolean;
    /** Initial expanded state for artifacts panel when no persisted preference exists */
    artifactsPanelDefaultExpanded?: boolean;
    /** localStorage key for artifacts panel expanded/collapsed state */
    artifactsPanelStorageKey?: string;
}
const NARROW_QUERY = '(max-width: 1023px)';
function ChatSessionCore(input: Omit<ChatSessionProps, 'sessionId'>) {
    const props = mergeProps({ className: '', artifactsPanelStorageKey: 'bichat.artifacts-panel.expanded' }, input);
    const { t } = useTranslation();
    const chat = useChatSession();
    const messaging = useChatMessaging();
    const composer = useChatInput();
    const toConfirm = () => composer.commandToConfirm === '/compact' ? 'Compact' : 'Clear';
    const deletes = () => {
        const text = t(`BiChat.Slash.${toConfirm()}Description`);
        return composer.commandToConfirm === '/clear' && composer.queuedBeforeCommand.length > 0 ? `${text} ${t('BiChat.Slash.ClearQueueDescription')}` : text;
    };
    let composerRef: MessageInputRef | undefined;

    const isArchived = () => chat.session?.status === 'archived';
    const readOnly = createMemo(() => Boolean(props.readOnly ?? props.isReadOnly) || isArchived() || (chat.session?.access ? !chat.session.access.canWrite : false));
    const composerDisabled = () => isOpenQuestionStatus(messaging.pendingQuestion?.status);
    const isLoading = () => chat.fetching && messaging.turns.length === 0 && !chat.session;
    const isWelcome = () => !chat.session && messaging.turns.length === 0 && !chat.error;
    const loadFailed = () => Boolean(chat.error && !chat.session && activeSessionId());
    const activeSessionId = () => chat.session?.id ?? (chat.currentSessionId && chat.currentSessionId !== 'new' ? chat.currentSessionId : undefined);

    const signals = useAnswerSignals();
    // While a chat loads or after it failed to, the view holds the previous one or nothing: its answer stays unread.
    const shownSessionId = createMemo(() => {
        const id = chat.currentSessionId;
        if (!id || id === 'new')
            return undefined;
        // A chat just created here is on the screen before the server has sent it back.
        const shown = chat.session ? chat.session.id === id : messaging.turns.length > 0 && !chat.fetching && !chat.error;
        return shown ? id : undefined;
    });
    createEffect(on(shownSessionId, (id) => {
        if (id && signals)
            onCleanup(signals.show(id));
    }));

    // --- Archive ---
    const [restoring, setRestoring] = createSignal(false);
    const restore = async () => {
        const id = chat.session?.id;
        if (!id)
            return;
        setRestoring(true);
        try {
            await props.dataSource.unarchiveSession(id);
            chat.retryFetchSession();
            announceSessionsUpdated('restored', id);
            props.onSessionRestored?.(id);
        }
        catch (reason) {
            console.error('Failed to restore session:', reason);
            chat.setError(t('BiChat.Archive.RestoreFailed'));
        }
        finally {
            setRestoring(false);
        }
    };

    // --- Members ---
    const [membersOpen, setMembersOpen] = createSignal(false);
    const [members, setMembers] = createSignal<SessionUser[]>();
    const loadMembers = (id: string | undefined) => {
        if (!id || !props.dataSource.listSessionMembers) {
            setMembers(undefined);
            return;
        }
        props.dataSource.listSessionMembers(id)
            .then((list) => { if (chat.session?.id === id) setMembers(list.map((member) => member.user)); })
            .catch(() => { if (chat.session?.id === id) setMembers(undefined); });
    };
    createEffect(on(() => chat.session?.id, loadMembers));
    const canShare = createMemo(() => Boolean(chat.session?.access?.canManageMembers && props.dataSource.listUsers && props.dataSource.listSessionMembers && props.dataSource.addSessionMember && props.dataSource.updateSessionMemberRole && props.dataSource.removeSessionMember));

    // --- Artifacts ---
    const [narrow, setNarrow] = createSignal(false);
    onMount(() => {
        const media = window.matchMedia(NARROW_QUERY);
        const update = () => setNarrow(media.matches);
        update();
        media.addEventListener('change', update);
        onCleanup(() => media.removeEventListener('change', update));
    });
    const [dockOpen, setDockOpen] = createSignal((readStored(props.artifactsPanelStorageKey) ?? String(Boolean(props.artifactsPanelDefaultExpanded))) === 'true');
    // The drawer covers the chat, so it opens only on request and is not remembered.
    const [drawerOpen, setDrawerOpen] = createSignal(false);
    const artifactsAvailable = () => Boolean(props.showArtifactsPanel && typeof props.dataSource.fetchSessionArtifacts === 'function' && activeSessionId() && !isLoading() && (chat.session || !chat.error));
    const artifactsOpen = () => narrow() ? drawerOpen() : dockOpen();
    const setArtifacts = (open: boolean) => {
        if (narrow()) {
            setDrawerOpen(open);
            return;
        }
        setDockOpen(open);
        writeStored(props.artifactsPanelStorageKey, String(open));
        if (open)
            window.dispatchEvent(new CustomEvent('bichat:artifacts-panel-expanded', { detail: { expanded: true } }));
    };

    const actions = () => (<>
      <Show when={canShare()}>
        <button type="button" onClick={() => setMembersOpen(true)} class="bichat-btn bichat-btn--quiet" aria-label={t('BiChat.Share.Button')} title={t('BiChat.Share.Title')}><ShareNetwork size={16}/><span class="hidden sm:inline">{t('BiChat.Share.Button')}</span></button>
      </Show>
      <Show when={artifactsAvailable()}>
        <button type="button" onClick={() => setArtifacts(!artifactsOpen())} class="bichat-btn bichat-btn--quiet" aria-label={t(artifactsOpen() ? 'BiChat.Artifacts.ToggleHide' : 'BiChat.Artifacts.ToggleShow')} aria-expanded={artifactsOpen()} title={t(artifactsOpen() ? 'BiChat.Artifacts.ToggleHide' : 'BiChat.Artifacts.ToggleShow')}><SidebarIcon size={16} mirrored/><span class="hidden sm:inline">{t('BiChat.Artifacts.Title')}</span></button>
      </Show>
      {props.actionsSlot}
    </>);
    const composerView = (containerClass?: string) => {
        // Read once: every read of a JSX prop mounts another copy of the host's component.
        const hidden = () => readOnly() || loadFailed();
        const inputHeader = children(() => hidden() ? undefined : props.inputHeaderSlot);
        return (<Show when={!hidden()}>
        <Show when={inputHeader()}><div class={containerClass ? 'pt-6' : 'px-4 pt-2'}><div class="bichat-column">{inputHeader()}</div></div></Show>
        <MessageInput ref={(handle) => { composerRef = handle; }} message={composer.message} loading={messaging.loading} isStreaming={messaging.isStreaming} fetching={chat.fetching} disabled={composerDisabled()} commandError={composer.inputError} onClearCommandError={() => composer.setInputError(null)} debugMode={chat.debugMode} debugSessionUsage={chat.sessionDebugUsage} debugLimits={chat.debugLimits} debugAllowed={chat.debugAllowed} onMessageChange={composer.setMessage} onSubmit={composer.handleSubmit} messageQueue={composer.messageQueue} onUnqueue={composer.handleUnqueue} onRemoveQueueItem={composer.removeQueueItem} onUpdateQueueItem={composer.updateQueueItem} onCancelStreaming={messaging.cancel} reasoningEffortOptions={chat.reasoningEffortOptions} reasoningEffort={chat.reasoningEffort} onReasoningEffortChange={chat.setReasoningEffort} containerClassName={containerClass && inputHeader() ? 'pt-2' : containerClass}/>
      </Show>);
    };
    const welcome = () => (<div class="bichat-welcome" data-testid="bichat-welcome">
        <div class="bichat-column">
          <Show when={props.welcomeSlot} fallback={<WelcomeContent title={props.welcome?.title ?? t('BiChat.Welcome.Title')} description={props.welcome?.description ?? t('BiChat.Welcome.Subtitle')} prompts={props.welcome?.prompts} onPromptSelect={(prompt) => { composer.setMessage(prompt); composerRef?.focus(); }} disabled={messaging.loading || composerDisabled()}/>}>{(slot) => slot()}</Show>
          <Show when={messaging.streamError}>{(error) => <div class="pt-4"><StreamError error={error()} compact showProviderLink={chat.debugMode} onRetry={messaging.streamErrorRetryable ? () => void messaging.retryLastMessage() : undefined} onDismiss={messaging.clearStreamError}/></div>}</Show>
          <div class="bichat-welcome-foot">
            {composerView('pt-6')}
            <p class="bichat-meta m-0 mt-3 text-center">{t('BiChat.Welcome.Disclaimer')}</p>
          </div>
        </div>
      </div>);
    const conversation = () => (<>
        <Show when={isArchived()}><ArchiveBanner show onRestore={restore} restoring={restoring()}/></Show>
        <MessageList renderUserTurn={props.renderUserTurn} renderAssistantTurn={props.renderAssistantTurn} historyArtifactSlot={props.historyArtifactSlot} thinkingVerbs={props.thinkingVerbs} readOnly={readOnly()}/>
        <Show when={messaging.isCompacting}><div class="flex justify-center px-4 pb-2"><CompactionDoodle title={t('BiChat.Slash.CompactingTitle')} subtitle={t('BiChat.Slash.CompactingSubtitle')}/></div></Show>
        <AnswerNotificationOffer sessionId={activeSessionId()}/>
        {composerView()}
      </>);
    return (<section data-testid="bichat-session" class={`bichat-session bichat-page flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden ${props.className}`}>
      <Show when={props.headerSlot} fallback={<ChatHeader session={chat.session} loading={isLoading()} untitled={Boolean(chat.error && !chat.session)} onBack={props.onBack} readOnly={readOnly()} logoSlot={props.logoSlot} actionsSlot={actions()} members={members() ?? (chat.session?.owner ? [chat.session.owner] : undefined)} onMembersClick={canShare() ? () => setMembersOpen(true) : undefined}/>}>{(slot) => slot()}</Show>
      <Show when={chat.error}>{(error) => <Alert variant="error" title={t(chat.session ? 'BiChat.Error.SomethingWentWrong' : 'BiChat.Error.SessionLoadFailed')} message={error()} onDismiss={chat.session ? () => chat.setError(null) : undefined} onRetry={chat.errorRetryable ? chat.retryFetchSession : undefined}/>}</Show>
      {/* overflow-clip, not overflow-hidden: focusing a control near the bottom must not scroll this box. */}
      <div class="relative flex min-h-0 flex-1 overflow-clip">
        <div class="flex min-h-0 min-w-0 flex-1 flex-col">
          <Show when={!isLoading()} fallback={<div class="min-h-0 flex-1 overflow-hidden px-4 py-6"><div class="bichat-column"><MessageListSkeleton/></div></div>}>
            <Show when={isWelcome()} fallback={conversation()}>{welcome()}</Show>
          </Show>
        </div>
        <Show when={artifactsAvailable() && artifactsOpen() && activeSessionId()} keyed>
          {(id) => <ArtifactsDock dataSource={props.dataSource} sessionId={id} isStreaming={messaging.isStreaming} allowDrop={!readOnly()} narrow={narrow()} storageKey={props.artifactsPanelStorageKey} onClose={() => setArtifacts(false)}/>}
        </Show>
      </div>
      <Show when={canShare()}><SessionMembersModal isOpen={membersOpen()} sessionId={chat.session?.id} dataSource={props.dataSource} onClose={() => { setMembersOpen(false); loadMembers(chat.session?.id); }}/></Show>
      <ConfirmModal isOpen={composer.commandToConfirm !== null} isDanger title={t(`BiChat.Slash.${toConfirm()}ConfirmTitle`)} message={deletes()} confirmText={t(`BiChat.Slash.${toConfirm()}Title`)} onCancel={composer.cancelCommand} onConfirm={() => void composer.confirmCommand()}/>
    </section>);
}
export function ChatSession(props: ChatSessionProps) {
    const [local, coreProps] = splitProps(props, ['dataSource', 'sessionId', 'rateLimiter', 'onSessionCreated']);
    return (<ChatSessionProvider dataSource={local.dataSource} sessionId={local.sessionId} rateLimiter={local.rateLimiter} onSessionCreated={local.onSessionCreated}>
      <FigureRecordsProvider dataSource={local.dataSource}><ChatSessionCore dataSource={local.dataSource} {...coreProps}/></FigureRecordsProvider>
    </ChatSessionProvider>);
}
export type { ChatSessionProps };
