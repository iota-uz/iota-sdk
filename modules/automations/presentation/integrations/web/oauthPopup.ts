import type { OAuthReturn } from './ConnectionForm'

export function oauthChannel(receipt: string): BroadcastChannel {
  return new BroadcastChannel('automations.oauth.' + receipt)
}

export function publishOAuthReturn(location: Location): void {
  const receipt = new URLSearchParams(location.hash.slice(1)).get('oauth-receipt')
  if (!receipt || !/^[a-f0-9]{64}$/.test(receipt) || typeof BroadcastChannel === 'undefined') return
  const query = new URLSearchParams(location.search)
  const connectedId = query.get('connected')
  const error = query.get('oauth_error')
  if (!connectedId && !error) return
  const result: OAuthReturn = connectedId ? { connectedId } : { error: error! }
  const channel = oauthChannel(receipt)
  channel.postMessage(result)
  channel.close()
}
