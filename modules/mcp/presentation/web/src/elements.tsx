import { render } from 'solid-js/web'
import { CopyAgentRef } from './CopyAgentRef'
import { MCPApp, MCP_VIEWS, type MCPAppProps, type MCPView } from './MCPApp'

export const MCP_APP_TAG = 'iota-mcp-app'
export const MCP_REF_TAG = 'iota-mcp-ref'

/** Renders the MCP app into el; returns the dispose function. */
export function mountMCPApp(el: HTMLElement, props: MCPAppProps = {}): () => void {
  return render(() => <MCPApp {...props} />, el)
}

const attr = (el: Element, name: string) => el.getAttribute(name) ?? undefined
const langOf = (el: Element) => el.closest('[lang]')?.getAttribute('lang') ?? undefined

/** The props an <iota-mcp-app> carries in its attributes. */
export function propsFromAttributes(el: Element): MCPAppProps {
  const view = attr(el, 'view')
  return {
    view: view && (MCP_VIEWS as readonly string[]).includes(view) ? (view as MCPView) : undefined,
    planId: attr(el, 'plan-id'),
    basePath: attr(el, 'base-path'),
    routeBase: attr(el, 'route-base'),
    serverName: attr(el, 'server-name'),
    lang: langOf(el),
    nav: attr(el, 'nav') !== 'false',
  }
}

/**
 * Registers <iota-mcp-app view="approvals" base-path="/mcp-ui" route-base="/mcp"> (one of connections,
 * approvals, plan with plan-id, activity, policies, problems; read from the URL when no view is set) and
 * <iota-mcp-ref entity="invoice" ref-id="42" mode="prompt">. Light DOM, so the page's theme applies.
 */
export function defineMCPElements(): void {
  if (typeof customElements === 'undefined') return
  if (!customElements.get(MCP_APP_TAG)) {
    customElements.define(MCP_APP_TAG, class extends HTMLElement {
      static observedAttributes = ['view', 'plan-id', 'base-path', 'route-base', 'server-name', 'nav', 'lang']
      private dispose?: () => void
      connectedCallback() { this.remount() }
      disconnectedCallback() { this.dispose?.(); this.dispose = undefined }
      attributeChangedCallback() { if (this.dispose) this.remount() }
      private remount() {
        this.dispose?.()
        this.textContent = ''
        this.dispose = mountMCPApp(this, propsFromAttributes(this))
      }
    })
  }
  if (!customElements.get(MCP_REF_TAG)) {
    customElements.define(MCP_REF_TAG, class extends HTMLElement {
      private dispose?: () => void
      connectedCallback() {
        const entity = attr(this, 'entity')
        const id = attr(this, 'ref-id')
        if (!entity || !id) return
        const mode = attr(this, 'mode') === 'prompt' ? 'prompt' : 'ref'
        this.textContent = ''
        this.dispose = render(() => <CopyAgentRef entity={entity} id={id} mode={mode} label={attr(this, 'label')} lang={langOf(this)} />, this)
      }
      disconnectedCallback() { this.dispose?.(); this.dispose = undefined }
    })
  }
}
