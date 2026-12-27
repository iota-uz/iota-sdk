import { createMemo, createSignal, createUniqueId, For, lazy, Match, mergeProps, Show, Suspense, Switch, type JSX } from 'solid-js';
import { ArrowsClockwise, CaretRight } from '../icons';
import { formatRelativeTime } from '../utils/dateFormatting';
import CodeOutputsPanel from './CodeOutputsPanel';
import StreamingCursor from './StreamingCursor';
import { ChartCard } from './ChartCard';
import { CopyButton } from './CopyButton';
import { Timestamp } from './Timestamp';
import { InteractiveTableCard } from './InteractiveTableCard';
import { TabbedTableGroup } from './TabbedTableGroup';
import { TabbedChartGroup } from './TabbedChartGroup';
import { SourcesPanel } from './SourcesPanel';
import { DownloadCard } from './DownloadCard';
import { InlineQuestionForm } from './InlineQuestionForm';
import { RetryActionArea } from './RetryActionArea';
import type { AssistantTurn, Citation, ChartData, Artifact, CodeOutput, PendingQuestion, RenderTableData } from '../types';
import { DebugPanel } from './DebugPanel';
import { Menu, MenuButton, MenuItem, MenuItems } from './Menu';
import { renderSlot } from './slot';
import { AnswerTablesContext, type AnswerTable } from '../context/AnswerTablesContext';
import { createAnswerCopy } from '../hooks/createAnswerCopy';
import { loadedTable } from '../hooks/useDataTable';
import { useTranslation } from '../hooks/useTranslation';
import { shouldRenderInlineRetry } from '../utils/assistantTurnState';
const MarkdownRenderer = lazy(() => import('./MarkdownRenderer').then((module) => ({ default: module.MarkdownRenderer })));
/* -------------------------------------------------------------------------------------------------
 * Slot Props Types
 * -----------------------------------------------------------------------------------------------*/
export interface AssistantMessageAvatarSlotProps {
    /** Default text */
    text: string;
}
export interface AssistantMessageContentSlotProps {
    /** Message content (markdown) */
    content: string;
    /** Citations */
    citations?: Citation[];
    /** Whether streaming is active */
    isStreaming: boolean;
}
export interface AssistantMessageSourcesSlotProps {
    /** Citations to display */
    citations: Citation[];
}
export interface AssistantMessageChartsSlotProps {
    /** Chart data array */
    charts: ChartData[];
}
export interface AssistantMessageCodeOutputsSlotProps {
    /** Code execution outputs */
    outputs: CodeOutput[];
}
export interface AssistantMessageTablesSlotProps {
    /** Interactive table payloads */
    tables: RenderTableData[];
}
export interface AssistantMessageArtifactsSlotProps {
    /** Downloadable artifacts */
    artifacts: Artifact[];
}
export interface AssistantMessageActionsSlotProps {
    /** Copy content to clipboard */
    onCopy: () => void;
    /** Regenerate response, optionally with a specific model id */
    onRegenerate?: (model?: string) => void;
    /** Available models that can be picked for regenerate */
    regenerateModels?: RegenerateModelOption[];
    /** Formatted timestamp */
    timestamp: string;
    /** Whether copy action is available */
    canCopy: boolean;
    /** Whether regenerate action is available */
    canRegenerate: boolean;
}
export interface RegenerateModelOption {
    /** Model id passed to onRegenerate */
    id: string;
    /** Translation key (or label) shown in the picker */
    label: string;
}
export interface AssistantMessageExplanationSlotProps {
    /** Explanation content (markdown) */
    explanation: string;
    /** Whether expanded */
    isExpanded: boolean;
    /** Toggle expansion */
    onToggle: () => void;
}
/* -------------------------------------------------------------------------------------------------
 * Component Types
 * -----------------------------------------------------------------------------------------------*/
export interface AssistantMessageSlots {
    /** Custom avatar renderer */
    avatar?: JSX.Element | ((props: AssistantMessageAvatarSlotProps) => JSX.Element);
    /** Custom content renderer */
    content?: JSX.Element | ((props: AssistantMessageContentSlotProps) => JSX.Element);
    /** Custom sources renderer */
    sources?: JSX.Element | ((props: AssistantMessageSourcesSlotProps) => JSX.Element);
    /** Custom charts renderer */
    charts?: JSX.Element | ((props: AssistantMessageChartsSlotProps) => JSX.Element);
    /** Custom code outputs renderer */
    codeOutputs?: JSX.Element | ((props: AssistantMessageCodeOutputsSlotProps) => JSX.Element);
    /** Custom table renderer */
    tables?: JSX.Element | ((props: AssistantMessageTablesSlotProps) => JSX.Element);
    /** Custom artifacts renderer */
    artifacts?: JSX.Element | ((props: AssistantMessageArtifactsSlotProps) => JSX.Element);
    /** Custom actions renderer */
    actions?: JSX.Element | ((props: AssistantMessageActionsSlotProps) => JSX.Element);
    /** Custom explanation renderer */
    explanation?: JSX.Element | ((props: AssistantMessageExplanationSlotProps) => JSX.Element);
}
export interface AssistantMessageClassNames {
    /** Root container */
    root?: string;
    /** Inner content wrapper */
    wrapper?: string;
    /** Avatar container */
    avatar?: string;
    /** Message bubble */
    bubble?: string;
    /** Code outputs container */
    codeOutputs?: string;
    /** Charts container */
    charts?: string;
    /** Tables container */
    tables?: string;
    /** Artifacts container */
    artifacts?: string;
    /** Sources container */
    sources?: string;
    /** Explanation container */
    explanation?: string;
    /** Actions container */
    actions?: string;
    /** Action button */
    actionButton?: string;
    /** Timestamp */
    timestamp?: string;
}
export interface AssistantMessageProps {
    /** Assistant turn data */
    turn: AssistantTurn;
    /** Turn ID for regenerate operations */
    turnId?: string;
    /** When true, this is the last turn (Regenerate button shown only on last assistant message) */
    isLastTurn?: boolean;
    /** Whether response is being streamed */
    isStreaming?: boolean;
    /** Pending question for HITL */
    pendingQuestion?: PendingQuestion | null;
    /** Slot overrides */
    slots?: AssistantMessageSlots;
    /** Class name overrides */
    classNames?: AssistantMessageClassNames;
    /** Copy handler: the answer without Markdown marks, and the same as HTML. By default both go to the clipboard. */
    onCopy?: (content: string, html?: string) => Promise<void> | void;
    /** Regenerate handler. The optional `model` argument is the id chosen from the
     *  Fast/Deep picker; when omitted the current session model is used. */
    onRegenerate?: (turnId: string, model?: string) => Promise<void> | void;
    /** Models offered when the user clicks the regenerate button. When two or more
     *  options are provided a Fast/Deep picker is shown; otherwise regenerate is
     *  triggered immediately with the active model. */
    regenerateModels?: RegenerateModelOption[];
    /** Send message handler (for markdown links) */
    onSendMessage?: (content: string) => void;
    /** Whether sending is disabled */
    sendDisabled?: boolean;
    /** Hide avatar */
    hideAvatar?: boolean;
    /** Hide actions */
    hideActions?: boolean;
    /** Hide timestamp */
    hideTimestamp?: boolean;
    /** Show debug panel */
    showDebug?: boolean;
}
const FORM_STATUSES = new Set(['PENDING', 'ANSWER_RESUME_FAILED', 'REJECT_RESUME_FAILED']);
const RESUME_STATUSES = new Set(['ANSWER_SUBMITTED', 'REJECT_SUBMITTED']);
const defaultClassNames: Required<AssistantMessageClassNames> = {
    root: 'group flex min-w-0 gap-3',
    wrapper: 'flex min-w-0 flex-1 flex-col gap-3',
    avatar: 'bichat-avatar h-8 w-8 text-xs',
    bubble: 'prose min-w-0',
    codeOutputs: 'min-w-0',
    charts: 'min-w-0',
    tables: 'flex min-w-0 flex-col gap-3',
    artifacts: 'flex min-w-0 flex-col gap-2',
    sources: '',
    explanation: 'min-w-0',
    actions: 'bichat-actions -ml-1.5',
    actionButton: 'bichat-icon-btn bichat-icon-btn--sm',
    timestamp: 'ml-1.5 bichat-meta',
};
export function AssistantMessage(input: AssistantMessageProps) {
    const props = mergeProps({ isLastTurn: false, isStreaming: false, sendDisabled: false, hideAvatar: false, hideActions: false, hideTimestamp: false, showDebug: false } as const, input);
    const { t, locale } = useTranslation();
    const [explanationOpen, setExplanationOpen] = createSignal(false);
    const explanationId = createUniqueId();
    const classes = createMemo<Required<AssistantMessageClassNames>>(() => ({ ...defaultClassNames, ...Object.fromEntries(Object.entries(props.classNames ?? {}).filter(([, value]) => value !== undefined)) }));
    const isSystem = () => props.turn.role === 'system';
    const hasContent = () => !!props.turn.content?.trim();
    const hasExplanation = () => !!props.turn.explanation?.trim();
    const hasResult = () => hasContent() || hasExplanation() || !!props.turn.codeOutputs?.length || !!props.turn.charts?.length || !!props.turn.renderTables?.length || !!props.turn.artifacts?.length;
    const question = createMemo(() => {
        const pending = props.pendingQuestion;
        if (!pending)
            return undefined;
        const matches = pending.turnId ? pending.turnId === props.turnId || pending.turnId === props.turn.id : props.isLastTurn;
        return matches ? pending : undefined;
    });
    const hitl = (): 'form' | 'resuming' | 'waiting' | undefined => {
        const status = question()?.status;
        if (status && FORM_STATUSES.has(status))
            return 'form';
        if (status && RESUME_STATUSES.has(status))
            return 'resuming';
        return props.turn.lifecycle === 'waiting_for_human_input' ? 'waiting' : undefined;
    };
    const canRegenerate = () => !!props.onRegenerate && !!props.turnId && !isSystem() && props.isLastTurn;
    const regenerate = (model?: string) => {
        if (canRegenerate())
            void props.onRegenerate?.(props.turnId!, model);
    };
    const models = () => props.regenerateModels ?? [];
    const sendDisabled = () => props.sendDisabled || props.isStreaming;
    const canCopy = () => hasContent() || !!props.turn.charts?.length || !!props.turn.renderTables?.length;
    const answerTables = new Set<AnswerTable>();
    const answerCopy = createAnswerCopy();
    const copy = () => answerCopy.copyAnswer({
        charts: props.turn.charts,
        // A table drawn by a host's own slot has no card to ask, so it is copied as loaded.
        tables: props.turn.renderTables?.map((table) => ([...answerTables].find((entry) => entry.table().id === table.id)?.read ?? (() => loadedTable(table, t, locale)))()),
        content: props.turn.content,
        citations: props.turn.citations,
    }, props.onCopy && ((content) => props.onCopy!(content.text, content.html)));
    const contentSlotProps: AssistantMessageContentSlotProps = {
        get content() { return props.turn.content; },
        get citations() { return props.turn.citations; },
        get isStreaming() { return props.isStreaming; },
    };
    const actionsSlotProps: AssistantMessageActionsSlotProps = {
        onCopy: () => void copy(),
        get onRegenerate() { return canRegenerate() ? regenerate : undefined; },
        get regenerateModels() { return props.regenerateModels; },
        get timestamp() { return formatRelativeTime(props.turn.createdAt, t, locale); },
        get canCopy() { return canCopy(); },
        get canRegenerate() { return canRegenerate(); },
    };
    const explanationSlotProps: AssistantMessageExplanationSlotProps = {
        get explanation() { return props.turn.explanation || ''; },
        get isExpanded() { return explanationOpen(); },
        onToggle: () => setExplanationOpen(value => !value),
    };
    const loading = () => <p class="bichat-meta">{t('BiChat.Common.Loading')}</p>;
    const avatarText = () => isSystem() ? 'SYS' : 'AI';
    return (<div class={classes().root}>
      <Show when={!props.hideAvatar && props.slots?.avatar !== undefined}>
        <div class={classes().avatar}>{renderSlot(props.slots?.avatar, { get text() { return avatarText(); } }, avatarText)}</div>
      </Show>
      <div class={classes().wrapper}>
        <Show when={shouldRenderInlineRetry(props.turn, canRegenerate()) && !hasResult() && !hitl()}><RetryActionArea onRetry={() => regenerate()}/></Show>

        <Show when={props.turn.codeOutputs?.length}>
          <div class={classes().codeOutputs}>{renderSlot(props.slots?.codeOutputs, { get outputs() { return props.turn.codeOutputs ?? []; } }, () => <CodeOutputsPanel outputs={props.turn.codeOutputs!}/>)}</div>
        </Show>

        <Show when={props.turn.charts?.length}>
          <div class={classes().charts}>
            {renderSlot(props.slots?.charts, { get charts() { return props.turn.charts ?? []; } }, () => (<Show when={props.turn.charts!.length > 1} fallback={<ChartCard chartData={props.turn.charts![0]}/>}><TabbedChartGroup charts={props.turn.charts!}/></Show>))}
          </div>
        </Show>

        <Show when={props.turn.renderTables?.length}>
          <div class={classes().tables}><AnswerTablesContext.Provider value={answerTables}>
            {renderSlot(props.slots?.tables, { get tables() { return props.turn.renderTables ?? []; } }, () => (<Show when={props.turn.renderTables!.length > 1} fallback={<InteractiveTableCard table={props.turn.renderTables![0]} onSendMessage={props.onSendMessage} sendDisabled={sendDisabled()}/>}><TabbedTableGroup tables={props.turn.renderTables!} onSendMessage={props.onSendMessage} sendDisabled={sendDisabled()}/></Show>))}
          </AnswerTablesContext.Provider></div>
        </Show>

        <Show when={hasContent()}>
          <div class={classes().bubble}>
            {renderSlot(props.slots?.content, contentSlotProps, () => (<Suspense fallback={loading()}><MarkdownRenderer content={props.turn.content} citations={props.turn.citations} sendMessage={props.onSendMessage} sendDisabled={sendDisabled()}/></Suspense>))}
            <Show when={props.isStreaming}><StreamingCursor /></Show>
          </div>
        </Show>

        <Show when={props.turn.artifacts?.length}>
          <div class={classes().artifacts}>
            {renderSlot(props.slots?.artifacts, { get artifacts() { return props.turn.artifacts ?? []; } }, () => <For each={props.turn.artifacts}>{artifact => <DownloadCard artifact={artifact}/>}</For>)}
          </div>
        </Show>

        <Show when={props.turn.citations?.length}>
          <div class={classes().sources}>{renderSlot(props.slots?.sources, { get citations() { return props.turn.citations ?? []; } }, () => <SourcesPanel citations={props.turn.citations!}/>)}</div>
        </Show>

        <Show when={hasExplanation()}>
          <div class={classes().explanation}>
            {renderSlot(props.slots?.explanation, explanationSlotProps, () => (<>
                <button type="button" onClick={() => setExplanationOpen(value => !value)} aria-expanded={explanationOpen()} aria-controls={explanationId} class="bichat-btn bichat-btn--quiet -ml-2 px-2">
                  <CaretRight size={12} weight="bold" class={`transition-transform duration-150 ${explanationOpen() ? 'rotate-90' : ''}`}/>
                  {t('BiChat.Assistant.Explanation')}
                </button>
                <Show when={explanationOpen()}><div id={explanationId} class="prose pt-1 bichat-text-2"><Suspense fallback={loading()}><MarkdownRenderer content={props.turn.explanation!}/></Suspense></div></Show>
              </>))}
          </div>
        </Show>

        <Show when={props.showDebug}><DebugPanel trace={props.turn.debug}/></Show>

        <Switch>
          <Match when={hitl() === 'form'}><InlineQuestionForm pendingQuestion={question()!}/></Match>
          <Match when={hitl() === 'resuming'}>
            <p role="status" class="flex items-center gap-2 bichat-label bichat-text-2">
              <span class="bichat-spinner bichat-text-3" aria-hidden="true"/>
              {t(question()?.status === 'REJECT_SUBMITTED' ? 'BiChat.InlineQuestion.DismissalSubmitted' : 'BiChat.InlineQuestion.AnswerSubmitted')}. {t('BiChat.InlineQuestion.ResumeInProgress')}…
            </p>
          </Match>
          <Match when={hitl() === 'waiting'}>
            <p role="status" class="flex items-center gap-2 bichat-label bichat-text-2"><span class="bichat-spinner bichat-text-3" aria-hidden="true"/>{t('BiChat.InlineQuestion.WaitingForDetails')}</p>
          </Match>
        </Switch>

        <Show when={hasResult() && !props.hideActions && !hitl() && !props.isStreaming}>
          <div class={classes().actions}>
            {renderSlot(props.slots?.actions, actionsSlotProps, () => (<>
                <Show when={canCopy()}><CopyButton onCopy={copy}/></Show>
                <Show when={canRegenerate()}>
                  <Show when={models().length > 1} fallback={<button type="button" onClick={() => regenerate()} class={classes().actionButton} aria-label={t('BiChat.Message.Regenerate')} title={t('BiChat.Message.Regenerate')}><ArrowsClockwise size={15}/></button>}>
                    <Menu class="inline-flex">
                      <MenuButton class={classes().actionButton} aria-label={t('BiChat.Message.Regenerate')} title={t('BiChat.Message.Regenerate')}><ArrowsClockwise size={15}/></MenuButton>
                      <MenuItems anchor="top start" class="bichat-menu">
                        <For each={models()}>{model => <MenuItem><button type="button" class="bichat-menu-item" onClick={() => regenerate(model.id)}>{t(model.label)}</button></MenuItem>}</For>
                      </MenuItems>
                    </Menu>
                  </Show>
                </Show>
                <Show when={!props.hideTimestamp}><Timestamp date={props.turn.createdAt} class={classes().timestamp}/></Show>
                <Show when={props.showDebug && props.turn.debug?.attempts?.[0]?.model}><span class="ml-1.5 bichat-meta">{props.turn.debug!.attempts![0].model}</span></Show>
              </>))}
          </div>
        </Show>
      </div>
    </div>);
}
export default AssistantMessage;
