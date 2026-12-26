import { type JSX, Show, ErrorBoundary as SolidErrorBoundary } from 'solid-js';
import { useTranslation } from '../hooks/useTranslation';
export interface ErrorInfo {
    componentStack?: string | null;
}
interface ErrorBoundaryProps {
    children: JSX.Element;
    fallback?: JSX.Element | ((error: Error, reset: () => void) => JSX.Element);
    onError?: (error: Error, info: ErrorInfo) => void;
    emergencyStrings?: {
        title: string;
        fallback: string;
        retry: string;
    };
}
function ErrorPanel(props: {
    title: string;
    text: string;
    retry: string;
    onReset?: () => void;
}) {
    return (<div class="flex min-h-[12rem] w-full flex-col items-center justify-center p-8 text-center" role="alert">
      <h2 class="bichat-dialog-title">{props.title}</h2>
      <p class="bichat-label bichat-text-2 m-0 mt-1 max-w-md">{props.text}</p>
      <Show when={props.onReset}><button type="button" onClick={() => props.onReset?.()} class="bichat-btn bichat-btn--secondary mt-4">{props.retry}</button></Show>
    </div>);
}
/** The error itself goes to the console and `onError`; the user sees what to do next. */
export function DefaultErrorContent(props: {
    error: Error | null;
    onReset?: () => void;
    resetLabel?: string;
    errorTitle?: string;
}) {
    const { t } = useTranslation();
    return <ErrorPanel title={props.errorTitle ?? t('BiChat.Error.SomethingWentWrong')} text={t('BiChat.Error.UnexpectedError')} retry={props.resetLabel ?? t('BiChat.Common.TryAgain')} onReset={props.onReset}/>;
}
export function ErrorBoundary(props: ErrorBoundaryProps) {
    const report = (cause: unknown) => {
        const error = cause instanceof Error ? cause : new Error(String(cause));
        console.error('Chat UI boundary caught an error', error);
        props.onError?.(error, {});
        return error;
    };
    return (<SolidErrorBoundary fallback={(cause, reset) => {
            const error = report(cause);
            const content = () => {
                const fallback = props.fallback;
                // Solid may compile a JSX prop to an accessor without arguments; only a render callback takes the error.
                return typeof fallback === 'function' && fallback.length > 0 ? fallback(error, reset) : fallback as JSX.Element ?? <DefaultErrorContent error={error} onReset={reset}/>;
            };
            // The configured fallback can crash too, for example without a translation context.
            return (<SolidErrorBoundary fallback={(secondary) => {
                    report(secondary);
                    return <ErrorPanel title={props.emergencyStrings?.title || 'Something went wrong'} text={props.emergencyStrings?.fallback || 'An unexpected UI error occurred.'} retry={props.emergencyStrings?.retry || 'Try again'} onReset={reset}/>;
                }}>
              {content()}
            </SolidErrorBoundary>);
        }}>{props.children}</SolidErrorBoundary>);
}
export default ErrorBoundary;
