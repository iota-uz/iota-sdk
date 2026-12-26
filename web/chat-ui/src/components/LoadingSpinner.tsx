import { For, Match, Show, Switch, mergeProps } from 'solid-js';
interface LoadingSpinnerProps {
    variant?: 'spinner' | 'dots' | 'pulse';
    size?: 'sm' | 'md' | 'lg';
    message?: string;
}
const DIAMETER = { sm: '1rem', md: '1.5rem', lg: '2.25rem' };
const DOT = { sm: '0.25rem', md: '0.375rem', lg: '0.5rem' };
export function LoadingSpinner(input: LoadingSpinnerProps) {
    const props = mergeProps({ variant: 'spinner' as const, size: 'md' as const }, input);
    return (<div class="bichat-text-3 inline-flex flex-col items-center justify-center gap-2" role="status">
      <Switch fallback={<span class="bichat-spinner" style={{ width: DIAMETER[props.size], height: DIAMETER[props.size] }}/>}>
        <Match when={props.variant === 'dots'}>
          <span class="flex gap-1"><For each={[0, 1, 2]}>{(index) => <span class="bichat-pulse-dot" style={{ width: DOT[props.size], height: DOT[props.size], 'animation-delay': `${index * 160}ms` }}/>}</For></span>
        </Match>
        <Match when={props.variant === 'pulse'}><span class="bichat-pulse-dot" style={{ width: DIAMETER[props.size], height: DIAMETER[props.size] }}/></Match>
      </Switch>
      <Show when={props.message}><span class="bichat-label">{props.message}</span></Show>
    </div>);
}
export default LoadingSpinner;
