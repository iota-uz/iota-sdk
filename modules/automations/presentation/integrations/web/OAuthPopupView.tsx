import { Show, createSignal, onCleanup, onMount } from 'solid-js'
import { Button } from '@iota-uz/sdk/solid-ui'
import type { OAuthReturn } from './ConnectionForm'
import type { RPC } from './Integrations.solid.generated'
import { oauthErrorText, type Translator } from './model'
import { oauthChannel } from './oauthPopup'

export function OAuthPopup(props: {
  t: Translator
  authorization: RPC['automations.connections.oauth_start']['result']
  onBack: () => void
  onResult: (result: OAuthReturn) => void
}) {
  const [stateError, setStateError] = createSignal(false)
  let link: HTMLAnchorElement | undefined
  onMount(() => {
    const channel = oauthChannel(props.authorization.popup_receipt!)
    channel.onmessage = (event: MessageEvent<OAuthReturn>) => {
      const result = event.data
      if (!result || (typeof result.connectedId !== 'string' && typeof result.error !== 'string')) return
      // A concurrent callback can consume the same state and still be exchanging its code.
      if (!result.connectedId && result.error === 'state') {
        setStateError(true)
        return
      }
      props.onResult(result)
    }
    onCleanup(() => channel.close())
    link?.focus()
  })
  return (
    <div class="flex flex-col items-start gap-4 p-4 md:p-6">
      <p class="text-sm text-200">{props.t('OAuth.PopupHint')}</p>
      <Show when={stateError()}>
        <p role="alert" class="text-sm text-pink" data-testid="oauth-state-error">{oauthErrorText(props.t, 'state')}</p>
      </Show>
      <a ref={link} class="btn btn-primary btn-normal" href={props.authorization.authorize_url} target="_blank" rel="noopener noreferrer" data-testid="oauth-open">
        {props.t('OAuth.OpenPopup')}
      </a>
      <Button variant="secondary" onClick={props.onBack}>{props.t('OAuth.BackToForm')}</Button>
    </div>
  )
}
