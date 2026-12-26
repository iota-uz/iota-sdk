import { createMemo, createSignal, For, Index, Match, mergeProps, Show, Switch } from 'solid-js';
import { CaretRight, Check, X } from '../icons';
import { ChatMark } from './ChatMark';
import type { ActivityStep } from '../types';
import { useTranslation } from '../hooks/useTranslation';
import { formatDuration } from '../utils/format';
import { getAgentLabel, getToolLabel } from '../utils/toolLabels';
import { groupSteps } from '../utils/activitySteps';
export interface ActivityTraceProps {
    thinkingContent: string;
    activeSteps: ActivityStep[];
    /** Consumer tool label prefix (e.g. 'Ali.Tools') for custom tool translations. */
    toolLabelPrefix?: string;
    className?: string;
}
const THINKING_LIMIT = 220;
function lastThought(content: string): string {
    const tail = content.trim().split('\n').slice(-2).join('\n');
    return tail.length > THINKING_LIMIT ? '…' + tail.slice(-THINKING_LIMIT) : tail;
}
function StepItem(props: { step: ActivityStep; toolLabelPrefix?: string }) {
    const { t, locale } = useTranslation();
    const label = () => props.step.type === 'thinking'
        ? t(props.step.status === 'completed' ? 'BiChat.Thinking.Done' : 'BiChat.Thinking.Thinking')
        : getToolLabel(t, props.step.toolName, props.step.arguments, props.toolLabelPrefix);
    const statusKey = () => props.step.status === 'failed' ? 'BiChat.Activity.Failed' : props.step.status === 'completed' ? 'BiChat.Activity.Completed' : 'BiChat.Activity.InProgress';
    return (<li class="flex min-w-0 items-center gap-2 py-0.5">
      <span class="flex w-3.5 flex-shrink-0 justify-center" role="img" aria-label={t(statusKey())}>
        <Switch fallback={<span class="bichat-spinner bichat-tone-blue"/>}>
          <Match when={props.step.status === 'failed'}><X size={13} weight="bold" class="bichat-danger"/></Match>
          <Match when={props.step.status === 'completed'}><Check size={13} weight="bold" class="bichat-tone-green"/></Match>
        </Switch>
      </span>
      <span class={`min-w-0 truncate ${props.step.status === 'active' ? 'bichat-text' : 'bichat-text-3'}`}>{label()}</span>
      <Show when={props.step.status === 'failed'}><span class="flex-shrink-0 bichat-danger" title={props.step.error}>{t('BiChat.Activity.Failed')}</span></Show>
      <Show when={props.step.durationMs != null}><span class="flex-shrink-0 bichat-meta">{formatDuration(props.step.durationMs!, locale)}</span></Show>
    </li>);
}
function AgentGroup(props: { agentName: string; steps: ActivityStep[]; toolLabelPrefix?: string }) {
    const { t } = useTranslation();
    const [open, setOpen] = createSignal(true);
    const done = () => props.steps.filter(step => step.status !== 'active').length;
    return (<li>
      <button type="button" onClick={() => setOpen(value => !value)} aria-expanded={open()} class="bichat-row flex items-center gap-2 py-0.5 pr-2 bichat-text-2">
        <span class="flex w-3.5 justify-center"><CaretRight size={11} weight="bold" class={`transition-transform duration-150 ${open() ? 'rotate-90' : ''}`}/></span>
        {getAgentLabel(t, props.agentName)}
        <span class="bichat-meta">{done()}/{props.steps.length}</span>
      </button>
      <Show when={open()}>
        <ul class="m-0 list-none p-0 pl-[1.375rem]"><Index each={props.steps}>{step => <StepItem step={step()} toolLabelPrefix={props.toolLabelPrefix}/>}</Index></ul>
      </Show>
    </li>);
}
export function ActivityTrace(input: ActivityTraceProps) {
    const props = mergeProps({ className: '' } as const, input);
    const groups = createMemo(() => groupSteps(props.activeSteps));
    const agentNames = createMemo(() => groups().agentGroups.map(([name]) => name), [], { equals: (a, b) => a.length === b.length && a.every((name, index) => name === b[index]) });
    const stepsOf = (name: string) => groups().agentGroups.find(([candidate]) => candidate === name)?.[1] ?? [];
    return (<Show when={props.thinkingContent || props.activeSteps.length > 0}>
      <div class={`min-w-0 bichat-label ${props.className}`} role="status" aria-live="polite" aria-relevant="additions">
        <Show when={props.thinkingContent}>
          <p class="flex min-w-0 items-start gap-2 pb-1 bichat-text-2">
            <Show when={props.activeSteps.length === 0} fallback={<span class="w-3.5 flex-shrink-0"/>}><span class="flex h-5 w-3.5 flex-shrink-0 items-center justify-center"><ChatMark busy size={14}/></span></Show>
            <span class="min-w-0 whitespace-pre-line break-words">{lastThought(props.thinkingContent)}</span>
          </p>
        </Show>
        <ul class="m-0 list-none p-0">
          <Index each={groups().topLevel}>{step => <StepItem step={step()} toolLabelPrefix={props.toolLabelPrefix}/>}</Index>
          <For each={agentNames()}>{name => <AgentGroup agentName={name} steps={stepsOf(name)} toolLabelPrefix={props.toolLabelPrefix}/>}</For>
        </ul>
      </div>
    </Show>);
}
