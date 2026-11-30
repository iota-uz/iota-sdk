import { ErrorBoundary, Match, Switch, createSignal, lazy, onCleanup, onMount, Suspense, type Component, type JSX } from 'solid-js'
import { FetchRPCTransport, RPCClient, useClientHost, type SolidRouteProps } from '@iota-uz/sdk/solid'
import { EditorSkeleton } from '@iota-uz/sdk/automation-editor'
import { Button, Skeleton, ToastProvider, useToast } from '@iota-uz/sdk/solid-ui'
import '@iota-uz/sdk/automation-editor/styles.css'
import { rpcContracts, type Props } from './Automations.solid.generated'
import { AppContext, useApp, type Call, type Ctx } from './context'
import { List } from './List'
import { editorLocale, errorCode, errorText, graphPath, translator } from './model'

// The editor page and, through it, the editor's canvas chunk load only on a graph's page (AL4, P3).
const EditorPage = lazy(() => import('./EditorPage'))
// The section «Backtests» of a graph (#1389) loads only on its page.
const BacktestsPage = lazy(() => import('./Backtests'))
// The section «Notifications» (#1351) loads only on its page.
const NotificationsPage = lazy(() => import('./NotificationsPage'))

/** Automations is the screen of /automations, /automations/new, /automations/notifications and /automations/{id}. */
const Automations: Component<SolidRouteProps<Props>> = (props) => (
  <ToastProvider>
    <Screen {...props} />
  </ToastProvider>
)
export default Automations

const Screen: Component<SolidRouteProps<Props>> = (props) => {
  const host = useClientHost()
  const toast = useToast()
  const init = props.route.initial
  const lang = host.locale.language
  const client = new RPCClient(new FetchRPCTransport(props.route.services?.rpc ?? `${init.basePath}/rpc`, host.session))
  const call: Call = (method, params, signal = new AbortController().signal) => {
    const contract = rpcContracts[method]
    return contract.kind === 'query'
      ? client.query(contract, params, signal)
      : client.mutate(contract, params, signal)
  }
  const [now, setNow] = createSignal(new Date())
  const timer = setInterval(() => setNow(new Date()), 60_000)
  onCleanup(() => clearInterval(timer))
  const ctx: Ctx = {
    t: translator((k) => host.locale.t(k)),
    lang,
    call,
    props: init,
    toast,
    now,
    navigate: (path) => window.location.assign(path),
  }
  return (
    <AppContext.Provider value={ctx}>
      {/* K2: one focus ring on the whole screen, its dialogs included (a native dialog stays in this subtree). */}
      <div lang={lang} class="iota-focus-scope min-w-0">
        <Switch>
          <Match when={init.view === 'list'}><List /></Match>
          <Match when={init.view === 'run'}><RunLink /></Match>
          <Match when={init.view === 'backtests'}>
            <ErrorBoundary fallback={(error) => {
              console.warn('automations: the backtests did not load', error)
              return (
                <div role="alert" class="m-4 flex flex-col items-start gap-3 rounded-lg border border-subtle p-6" data-testid="backtests-load-error">
                  <p>{ctx.t('Backtests.LoadFailed')}</p>
                  {/* The browser keeps a failed module import: a retry loads the page again. */}
                  <Button variant="secondary" onClick={() => window.location.reload()}>{ctx.t('Common.Retry')}</Button>
                </div>
              )
            }}>
              {/* S2: the chunk's wait draws the page's shape, not an empty box. */}
              <Suspense fallback={
                <div class="flex flex-col gap-4 p-4 md:p-6" role="status" aria-busy="true" aria-label={ctx.t('Common.Loading')} data-testid="backtests-chunk-loading">
                  <Skeleton variant="table" lines={4} />
                  <Skeleton variant="table" lines={3} />
                </div>
              }>
                <BacktestsPage />
              </Suspense>
            </ErrorBoundary>
          </Match>
          <Match when={init.view === 'notifications'}>
            <ErrorBoundary fallback={(error) => {
              console.warn('automations: the notifications section did not load', error)
              return (
                <div role="alert" class="m-4 flex flex-col items-start gap-3 rounded-lg border border-subtle p-6" data-testid="notifications-load-error">
                  <p>{ctx.t('Notifications.LoadFailed')}</p>
                  {/* The browser keeps a failed module import: a retry loads the page again. */}
                  <Button variant="secondary" onClick={() => window.location.reload()}>{ctx.t('Common.Retry')}</Button>
                </div>
              )
            }}>
              {/* S2: the chunk's wait draws the page's shape, not an empty box. */}
              <Suspense fallback={
                <div class="flex flex-col gap-4 p-4 md:p-6" role="status" aria-busy="true" aria-label={ctx.t('Common.Loading')} data-testid="notifications-chunk-loading">
                  <Skeleton variant="table" lines={3} />
                  <Skeleton variant="table" lines={5} />
                </div>
              }>
                <NotificationsPage />
              </Suspense>
            </ErrorBoundary>
          </Match>
          <Match when={init.view !== 'list'}>
            <ErrorBoundary fallback={(error) => {
              console.warn('automations: the editor did not load', error)
              return (
                <div role="alert" class="m-4 flex flex-col items-start gap-3 rounded-lg border border-subtle p-6" data-testid="editor-load-error">
                  <p>{ctx.t('Editor.LoadFailed')}</p>
                  {/* The browser keeps a failed module import: a retry loads the page again. */}
                  <Button variant="secondary" onClick={() => window.location.reload()}>{ctx.t('Common.Retry')}</Button>
                </div>
              )
            }}>
              <Suspense fallback={<div class="h-[calc(100vh-4rem)]"><EditorSkeleton locale={editorLocale(lang)} /></div>}>
                <EditorPage />
              </Suspense>
            </ErrorBoundary>
          </Match>
        </Switch>
      </div>
    </AppContext.Provider>
  )
}

/**
 * A link that knows only a run's id (a notification, a task, the journal: RV6, D3): the run names its
 * graph, and the graph's Runs tab opens on it. A run that is deleted or another tenant's is «not found».
 */
function RunLink(): JSX.Element {
  const app = useApp()
  const t = app.t
  const [missing, setMissing] = createSignal(false)
  const [failed, setFailed] = createSignal<string>()
  const open = async () => {
    setFailed(undefined)
    const run = app.props.run ?? ''
    try {
      const data = await app.call('automations.run', { run_id: run })
      // The node the link names stays chosen in the run (D1).
      const node = new URLSearchParams(window.location.search).get('node')
      window.location.replace(graphPath(app.props.basePath, data.run.automation_id, { run, ...(node ? { node } : {}) }))
    } catch (e) {
      if (errorCode(e) === 'not_found') setMissing(true)
      else setFailed(errorText(t, e, t('Actions.LoadRuns')))
    }
  }
  onMount(() => void open())
  return (
    <div class="m-4 flex flex-col items-start gap-3 rounded-lg border border-subtle p-6" data-testid="run-link">
      <Switch fallback={<p role="status" class="text-200">{t('Runs.Opening')}</p>}>
        <Match when={missing()}>
          <div role="alert" class="flex flex-col items-start gap-2" data-testid="run-not-found">
            <h1 class="text-lg font-medium">{t('Runs.NotFound')}</h1>
            <p class="text-200">{t('Runs.NotFoundText')}</p>
            <Button variant="secondary" href={app.props.basePath}>{t('Editor.BackToList')}</Button>
          </div>
        </Match>
        <Match when={failed()}>
          <div role="alert" class="flex flex-col items-start gap-2">
            <p>{failed()}</p>
            <Button variant="secondary" onClick={() => void open()}>{t('Common.Retry')}</Button>
          </div>
        </Match>
      </Switch>
    </div>
  )
}
