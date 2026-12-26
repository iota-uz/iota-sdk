/**
 * Internal types for the ChatMachine.
 *
 * These are implementation details — consumers use the existing
 * ChatSessionStateValue / ChatMessagingStateValue / ChatInputStateValue
 * types via the public hooks.
 */
import type { Session, ConversationTurn, PendingQuestion, CodeOutput, QueuedMessage, Attachment, ActivityStep, ChatDataSource, SessionDebugUsage, DebugLimits, SendMessageOptions, QuestionAnswers, ConfirmedCommand, } from '../types';
import type { RateLimiter } from '../utils/RateLimiter';
import type { Extensions } from '../types/iota';
// ---------------------------------------------------------------------------
// Machine configuration
// ---------------------------------------------------------------------------
export interface ChatMachineConfig {
    dataSource: ChatDataSource;
    rateLimiter: RateLimiter;
    onSessionCreated?: (sessionId: string) => void;
    /** Localizes the error text the machine stores for the interface. Without it the text stays English. */
    translate?: (key: string, params?: Record<string, string | number | boolean>) => string;
    /** Server settings for the chat: reasoning effort options and debug limits. Defaults to the window global. */
    extensions?: Extensions;
}
// ---------------------------------------------------------------------------
// Internal state
// ---------------------------------------------------------------------------
export interface SessionState {
    currentSessionId: string | undefined;
    session: Session | null;
    fetching: boolean;
    error: string | null;
    errorRetryable: boolean;
    debugModeBySession: Record<string, boolean>;
    debugLimits: DebugLimits | null;
    debugAllowed: boolean;
    reasoningEffort: string | undefined;
    reasoningEffortOptions?: string[];
    model: string | undefined;
}
export interface MessagingState {
    turns: ConversationTurn[];
    streamingContent: string;
    isStreaming: boolean;
    streamError: string | null;
    streamErrorRetryable: boolean;
    loading: boolean;
    pendingQuestion: PendingQuestion | null;
    codeOutputs: CodeOutput[];
    isCompacting: boolean;
    artifactsInvalidationTrigger: number;
    /** Ephemeral: accumulated reasoning/thinking content during streaming. */
    thinkingContent: string;
    /** Ephemeral: ordered list of activity steps (thinking, tools, delegations). */
    activeSteps: ActivityStep[];
    /** True when another tab/device has an active stream; show "generation in progress" and poll. */
    generationInProgress: boolean;
}
export interface InputState {
    message: string;
    inputError: string | null;
    messageQueue: QueuedMessage[];
    commandToConfirm: ConfirmedCommand | null;
    /** What the queue held when commandToConfirm was typed. `/clear` deletes these messages too; empty for a command that came from the queue. */
    queuedBeforeCommand: QueuedMessage[];
}
export interface ChatMachineState {
    session: SessionState;
    messaging: MessagingState;
    input: InputState;
}
// ---------------------------------------------------------------------------
// Snapshot types — satisfy existing context value interfaces
// ---------------------------------------------------------------------------
/**
 * Mirrors ChatSessionStateValue. Methods are stable (bound once on
 * machine construction) so they never trigger re-renders by identity change.
 */
export interface SessionSnapshot {
    session: Session | null;
    currentSessionId?: string;
    fetching: boolean;
    error: string | null;
    errorRetryable: boolean;
    debugMode: boolean;
    sessionDebugUsage: SessionDebugUsage;
    debugLimits: DebugLimits | null;
    debugAllowed: boolean;
    reasoningEffort: string | undefined;
    reasoningEffortOptions: string[] | undefined;
    model: string | undefined;
    setError: (error: string | null) => void;
    retryFetchSession: () => void;
    setReasoningEffort: (effort: string) => void;
    setModel: (model: string | undefined) => void;
}
/** Superset of ChatMessagingStateValue used internally by the state machine; includes internal-only fields such as generationInProgress. */
export interface MessagingSnapshot {
    turns: ConversationTurn[];
    streamingContent: string;
    isStreaming: boolean;
    streamError: string | null;
    streamErrorRetryable: boolean;
    loading: boolean;
    pendingQuestion: PendingQuestion | null;
    codeOutputs: CodeOutput[];
    isCompacting: boolean;
    compactionSummary: string | null;
    artifactsInvalidationTrigger: number;
    thinkingContent: string;
    activeSteps: ActivityStep[];
    generationInProgress: boolean;
    showActivityTrace: boolean;
    showTypingIndicator: boolean;
    sendMessage: (content: string, attachments?: Attachment[]) => Promise<void>;
    handleRegenerate?: (turnId: string, model?: string) => Promise<void>;
    handleEdit?: (turnId: string, newContent: string) => Promise<void>;
    handleCopy: (text: string) => Promise<void>;
    handleSubmitQuestionAnswers: (answers: QuestionAnswers) => void;
    handleRejectPendingQuestion: () => Promise<void>;
    retryLastMessage: () => Promise<void>;
    clearStreamError: () => void;
    cancel: () => void;
    setCodeOutputs: (outputs: CodeOutput[]) => void;
}
/** Mirrors ChatInputStateValue. */
export interface InputSnapshot {
    message: string;
    inputError: string | null;
    messageQueue: QueuedMessage[];
    setMessage: (message: string) => void;
    setInputError: (error: string | null) => void;
    handleSubmit: (e: {
        preventDefault: () => void;
    }, attachments?: Attachment[]) => void;
    handleUnqueue: () => {
        content: string;
        attachments: Attachment[];
    } | null;
    enqueueMessage: (content: string, attachments: Attachment[]) => boolean;
    removeQueueItem: (index: number) => void;
    updateQueueItem: (index: number, content: string) => void;
    /** A command that deletes messages was entered and waits for confirmCommand or cancelCommand. ChatSession asks the reader itself. */
    commandToConfirm: ConfirmedCommand | null;
    /** What the queue held when commandToConfirm was typed. `/clear` deletes these messages too; empty for a command that came from the queue. */
    queuedBeforeCommand: QueuedMessage[];
    confirmCommand: () => Promise<void>;
    cancelCommand: () => void;
}
// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------
export interface LastSendAttempt {
    content: string;
    attachments: Attachment[];
    options?: SendMessageOptions;
}
