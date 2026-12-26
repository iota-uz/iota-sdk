import { createMemo, Show } from 'solid-js';
import { ArrowClockwise, ArrowSquareOut, CaretRight, X } from '../icons';
import { useTranslation } from '../hooks/useTranslation';
const OPENAI_BILLING_URL = 'https://platform.openai.com/settings/organization/billing/overview';
const OPENAI_API_KEYS_URL = 'https://platform.openai.com/api-keys';
const OPENAI_STATUS_URL = 'https://status.openai.com';
interface ProviderErrorPresentation {
    titleKey: string;
    descriptionKey: string;
    retryable: boolean;
    adminAction?: boolean;
    action?: {
        href: string;
        labelKey: string;
    };
}
function providerErrorPresentation(error: string): ProviderErrorPresentation | null {
    if (error.includes('provider_billing_balance_exhausted')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderBalance.Title',
            descriptionKey: 'BiChat.StreamError.ProviderBalance.Details',
            retryable: false,
            adminAction: true,
            action: {
                href: OPENAI_BILLING_URL,
                labelKey: 'BiChat.StreamError.OpenBilling',
            },
        };
    }
    if (error.includes('provider_billing_') ||
        error.includes('provider_quota_exhausted') ||
        error.includes('insufficient_quota') ||
        error.includes('credit_balance_exhausted')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderBilling.Title',
            descriptionKey: 'BiChat.StreamError.ProviderBilling.Details',
            retryable: false,
            adminAction: true,
            action: {
                href: OPENAI_BILLING_URL,
                labelKey: 'BiChat.StreamError.OpenBilling',
            },
        };
    }
    if (error.includes('provider_auth_') || error.includes('provider_ip_not_authorized')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderAuth.Title',
            descriptionKey: 'BiChat.StreamError.ProviderAuth.Details',
            retryable: false,
            adminAction: true,
            action: {
                href: OPENAI_API_KEYS_URL,
                labelKey: 'BiChat.StreamError.OpenAPIKeys',
            },
        };
    }
    if (error.includes('provider_permission_denied') ||
        error.includes('provider_region_unsupported')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderAccess.Title',
            descriptionKey: 'BiChat.StreamError.ProviderAccess.Details',
            retryable: false,
            adminAction: true,
        };
    }
    if (error.includes('provider_rate_limited') || error.includes('provider_slow_down')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderRateLimit.Title',
            descriptionKey: 'BiChat.StreamError.ProviderRateLimit.Details',
            retryable: true,
        };
    }
    if (error.includes('provider_context_limit')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderContextLimit.Title',
            descriptionKey: 'BiChat.StreamError.ProviderContextLimit.Details',
            retryable: false,
        };
    }
    if (error.includes('provider_bad_request') ||
        error.includes('provider_unprocessable') ||
        error.includes('provider_not_found')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderRequest.Title',
            descriptionKey: 'BiChat.StreamError.ProviderRequest.Details',
            retryable: false,
            adminAction: true,
        };
    }
    if (error.includes('provider_timeout') || error.includes('provider_connection')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderConnection.Title',
            descriptionKey: 'BiChat.StreamError.ProviderConnection.Details',
            retryable: true,
        };
    }
    if (error.includes('provider_server_error') ||
        error.includes('provider_overloaded') ||
        error.includes('provider_response_failed') ||
        error.includes('provider_conflict')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderUnavailable.Title',
            descriptionKey: 'BiChat.StreamError.ProviderUnavailable.Details',
            retryable: true,
            action: {
                href: OPENAI_STATUS_URL,
                labelKey: 'BiChat.StreamError.OpenStatus',
            },
        };
    }
    if (error.includes('provider_response_incomplete')) {
        return {
            titleKey: 'BiChat.StreamError.ProviderIncomplete.Title',
            descriptionKey: 'BiChat.StreamError.ProviderIncomplete.Details',
            retryable: true,
        };
    }
    if (error.includes('stream_failed') || error.includes('an error occurred while processing your request')) {
        return {
            titleKey: 'BiChat.StreamError.Failed.Title',
            descriptionKey: 'BiChat.StreamError.Failed.Details',
            retryable: true,
        };
    }
    return null;
}
interface StreamErrorProps {
    /** Error message to display */
    error: string;
    /** Callback to retry the failed operation */
    onRetry?: () => void;
    /** Callback to regenerate the message */
    onRegenerate?: () => void;
    /** Callback to dismiss the error */
    onDismiss?: () => void;
    /** Whether to show compact mode (less padding) */
    compact?: boolean;
    /** Links to the provider's console and status page. They help an administrator, not a chat user. */
    showProviderLink?: boolean;
}
export function StreamError(props: StreamErrorProps) {
    const { t } = useTranslation();
    const provider = createMemo(() => providerErrorPresentation(props.error.toLowerCase()));
    return (<div class={`bichat-card bichat-wash--error flex items-start gap-2 ${props.compact ? 'px-3.5 py-3' : 'px-4 py-3.5'}`} role="alert">
      <div class="bichat-note flex-1">
        <span class="bichat-dot bichat-dot--error" aria-hidden="true"/>
        <div class="min-w-0 flex-1">
          <p class="font-medium bichat-text">{t(provider()?.titleKey ?? 'BiChat.StreamError.Unknown.Title')}</p>
          <p>{t(provider()?.descriptionKey ?? 'BiChat.StreamError.Unknown.Details')}</p>
          <Show when={provider()?.adminAction}><p>{t('BiChat.StreamError.AdminAction')}</p></Show>
          <Show when={!provider() && props.error}>
            <details class="bichat-disclosure mt-1">
              <summary class="bichat-meta inline-flex select-none items-center gap-1"><CaretRight size={11} class="bichat-disclosure-caret"/>{t('BiChat.StreamError.TechnicalDetails')}</summary>
              <pre class="m-0 mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-words font-mono text-xs">{props.error}</pre>
            </details>
          </Show>
          <div class="mt-2.5 flex flex-wrap items-center gap-2 empty:hidden">
            <Show when={props.onRetry && provider()?.retryable !== false}>
              <button type="button" onClick={() => props.onRetry?.()} class="bichat-btn bichat-btn--secondary"><ArrowClockwise size={14}/>{t('BiChat.StreamError.Retry')}</button>
            </Show>
            <Show when={props.onRegenerate}>
              <button type="button" onClick={() => props.onRegenerate?.()} class="bichat-btn">{t('BiChat.StreamError.Regenerate')}</button>
            </Show>
            <Show when={props.showProviderLink && provider()?.action}>{action => (<a href={action().href} target="_blank" rel="noreferrer" class="bichat-btn">{t(action().labelKey)}<ArrowSquareOut size={14}/></a>)}</Show>
          </div>
        </div>
      </div>
      <Show when={props.onDismiss}>
        <button type="button" onClick={() => props.onDismiss?.()} class="bichat-icon-btn bichat-icon-btn--sm -mr-1.5 -mt-1" aria-label={t('BiChat.Chat.DismissNotification')} title={t('BiChat.Chat.DismissNotification')}><X size={14}/></button>
      </Show>
    </div>);
}
