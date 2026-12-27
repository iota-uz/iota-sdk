import { For, createSignal, type JSX } from 'solid-js';
import { mountSolidClientRoute, CLIENT_BOOTSTRAP_VERSION, SDK_IDENTITY } from '@iota-uz/sdk/solid';
import * as ui from '@iota-uz/sdk/chat-ui';
import * as data from './gallery-data';
import { answers, makeAnsweringSource } from './answers';
import './gallery.css';

const params = new URLSearchParams(location.search);
const theme = params.get('theme') === 'dark' ? 'dark' : 'light';
document.documentElement.classList.toggle('dark', theme === 'dark');
const screen = params.get('screen');
const mode = (params.get('mode') ?? 'ok') as data.Scenario;
const only = params.get('only');
const app = document.getElementById('app')!;
app.dataset.mode = screen ? 'screen' : 'parts';
const context = {
 locale: params.get('lang') === 'uz' ? { language: 'uz', translations: data.uzbek } : { language: 'ru', translations: data.translations }, config: { basePath: '/chat' },
 user: { id: 1, email: 'user@example.com', permissions: [], firstName: data.me.firstName, lastName: data.me.lastName }, tenant: { id: 't', name: 'T' },
 extensions: { llm: { reasoningEffortOptions: ['low', 'medium', 'high'], models: params.get('models') === '1' ? [{ id: 'fast', label: 'Быстрая', default: true }, { id: 'precise', label: 'Точная' }] : undefined }, debug: { allowed: params.get('debug') === '1', limits: { policyMaxTokens: 180000, modelMaxTokens: 272000, effectiveMaxTokens: 180000, completionReserveTokens: 8000 } } },
} as unknown as ui.IotaContext;
Object.assign(window, { __APPLET_CONTEXT__: context });
const noop = () => {};
/** Questions the tables sent, for the tests to read. */
const sent: string[] = [];
Object.assign(window, { sent, commands: data.commands });
const send = (text: string) => { sent.push(text); };
// signals=1 follows answers across tabs; signals=down does it without the live channel.
const signals = params.get('signals');
const source = signals ? makeAnsweringSource({ channelDown: signals === 'down', lost: params.get('lost') === '1', broken: params.get('broken'), more: params.get('more') === '1' }) : data.makeSource(mode);
Object.assign(window, { answers });
const personal = { title: 'Добрый день, Дилноза', prompts: [{ text: 'Какая начисленная премия по ОСАГО за ноябрь 2026 года?' }, { text: 'Какие филиалы собрали больше всего премий с начала 2026 года?' }] };

function Screen() {
 const [session, setSession] = createSignal<string | undefined>(screen === 'chat' ? params.get('session') ?? 's1' : undefined);
 const [tab, setTab] = createSignal<ui.ActiveTab>(screen === 'all' ? 'all-chats' : 'my-chats');
 const [page, setPage] = createSignal(screen === 'archived-list' ? 'archived' : 'chat');
 const layout = () => <ui.BiChatLayout onNewChat={() => { setPage('chat'); setSession(undefined); }} renderSidebar={props => <ui.Sidebar {...props} dataSource={source} activeSessionId={session()} onSessionSelect={id => { setPage('chat'); setSession(id); props.onClose?.(); }} onNewChat={() => { setPage('chat'); setSession(undefined); props.onClose?.(); }} onArchivedView={() => setPage('archived')} showAllChatsTab activeTab={tab()} onTabChange={setTab}/>}>
  {page() === 'archived'
   ? <ui.ArchivedChatList dataSource={source} onBack={() => setPage('chat')} onSessionSelect={noop}/>
   : <ui.ChatSession dataSource={source} sessionId={session()} onSessionCreated={setSession} onBack={() => setSession(undefined)} showArtifactsPanel welcome={params.get('welcome') === '1' ? personal : undefined} artifactsPanelDefaultExpanded={params.get('artifacts') === '1'} inputHeaderSlot={params.get('models') === '1' ? <ui.ModelSelector/> : undefined}/>}
 </ui.BiChatLayout>;
 return signals ? <ui.AnswerSignalsProvider dataSource={source} onOpenSession={id => { setPage('chat'); setSession(id); }}>{layout()}</ui.AnswerSignalsProvider> : layout();
}

const parts: Record<string, () => JSX.Element> = {
 'alerts': () => <div class="space-y-3">{(['error', 'warning', 'success', 'info'] as const).map(variant => <ui.Alert variant={variant} title={{ error: 'Не удалось загрузить чат', warning: 'Нет связи с сервером', success: 'Чат восстановлен', info: 'Чат доступен только для чтения' }[variant]} message="Проверьте подключение и повторите попытку." onDismiss={noop} onRetry={variant === 'error' ? noop : undefined}/>)}</div>,
 'stream-errors': () => <div class="space-y-3"><ui.StreamError error="provider_timeout" onRetry={noop} onDismiss={noop}/><ui.StreamError error="provider_billing_balance_exhausted" onRetry={noop}/><ui.StreamError error="provider_server_error" onRetry={noop} onRegenerate={noop} compact/><ui.StreamError error="Непредвиденная ошибка" onRetry={noop}/></div>,
 'retry-area': () => <ui.RetryActionArea onRetry={noop}/>,
 'archive-banner': () => <div class="space-y-3"><ui.ArchiveBanner onRestore={async () => {}}/><ui.ArchiveBanner restoring onRestore={async () => {}}/></div>,
 'toasts': () => <div class="space-y-3">{(['success', 'error', 'warning', 'info'] as const).map(type => <ui.Toast id={type} type={type} duration={9_999_999} onDismiss={noop} message={{ success: 'Чат переименован', error: 'Не удалось архивировать чат', warning: 'Файл больше 20 МБ', info: 'Ссылка скопирована' }[type]} action={type === 'success' ? { label: 'Отменить', onClick: noop } : undefined}/>)}</div>,
 'sources': () => <ui.SourcesPanel citations={data.citations}/>,
 'downloads': () => <div class="space-y-2"><ui.DownloadCard artifact={{ type: 'excel', filename: 'premii-po-filialam.xlsx', url: '#', sizeReadable: '184 КБ', rowCount: 1240, description: 'Все филиалы, третий квартал' }}/><ui.DownloadCard artifact={{ type: 'pdf', filename: 'Отчёт для правления.pdf', url: '#' }}/></div>,
 'code-outputs': () => <ui.CodeOutputsPanel outputs={[{ type: 'text', content: 'count  32\nmean   220 361 408', filename: 'summary.txt', sizeBytes: 420, mimeType: 'text/plain' }, { type: 'image', content: data.pixel, filename: 'hist.png', sizeBytes: 24_000 }, { type: 'error', content: 'KeyError: premum' }]}/>,
 'code-block': () => <ui.CodeBlock language="sql" value={"select branch, sum(premium)\nfrom insurance.policies -- третий квартал\ngroup by branch;"}/>,
 'attachments': () => <div class="space-y-5"><ui.AttachmentGrid attachments={data.attachments as never} onRemove={noop} onView={noop}/><ui.AttachmentGrid attachments={data.attachments.slice(1) as never} readonly showCount pendingCount={1}/><div class="flex gap-3"><ui.AttachmentPreview attachment={data.attachments[0] as never} onRemove={noop} onClick={noop}/><ui.AttachmentUpload onAttachmentsSelected={noop}/></div></div>,
 'table': () => <ui.InteractiveTableCard table={data.table} onSendMessage={noop}/>,
 'table-names': () => <ui.InteractiveTableCard table={data.branchTable} onSendMessage={send} sendDisabled={params.get('busy') === '1'}/>,
 'table-months': () => <ui.InteractiveTableCard table={data.monthTable} onSendMessage={send}/>,
 'table-results': () => <ui.InteractiveTableCard table={data.resultTable} onSendMessage={send}/>,
 'table-products': () => <ui.InteractiveTableCard table={data.productTable} onSendMessage={send}/>,
 'tabbed-tables': () => <ui.TabbedTableGroup tables={[data.table, data.secondTable]} onSendMessage={noop}/>,
 'empty-table': () => <ui.InteractiveTableCard table={{ ...data.table, id: 'tbl-empty', rows: [], totalRows: 0 }}/>,
 'chart-bar': () => <ui.ChartCard chartData={data.chart}/>,
 'chart-gaps': () => <ui.ChartCard chartData={data.gapChart}/>,
 ...(params.has('markup') ? { 'chart-markup': () => <ui.ChartCard chartData={data.markupChart(params.get('markup') as never)}/> } : {}),
 'chart-donut': () => <ui.ChartCard chartData={data.donut}/>,
 'chart-empty': () => <ui.ChartCard chartData={{ ...data.chart, series: [] }}/>,
 'tabbed-charts': () => <ui.TabbedChartGroup charts={[data.lineChart, data.chart]}/>,
 'activity': () => <div class="space-y-6"><ui.ActivityTrace thinkingContent="Проверяю, какие филиалы закрыли период, чтобы не смешивать предварительные данные с итоговыми." activeSteps={data.steps}/><ui.TypingIndicator verbs={['Анализирую данные']}/></div>,
 'debug': () => <div><ui.DebugPanel trace={data.trace}/><ui.DebugPanel/></div>,
 'system-message': () => <ui.SystemMessage content={'**Сводка разговора.** Обсудили премии по филиалам за третий квартал.\n\n- Ташкент вырос на 842 млн сум.\n- Нукус падает второй месяц.\n- Договорились сверить план.\n\n' + 'Данные за сентябрь предварительные, поэтому итоговые цифры изменятся после закрытия периода. '.repeat(6)} createdAt={data.ago(30)} onCopy={noop}/>,
 'question-form': () => <ui.QuestionForm pendingQuestion={data.pendingQuestion()} sessionId="s1" onSubmit={async () => {}} onCancel={noop}/>,
 'mcp-cards': () => <div><ui.MCPApprovalCard lang="ru" plan={{ id: 'p1', plan_hash: 'h', title: 'Обновить тариф КАСКО для такси', summary: 'Базовая ставка 4,2 % → 4,6 % с 1 ноября', client_name: 'Claude', change_count: 3, policy_reasons: ['Меняет действующий тариф'] }}/><ui.MCPUndoBanner lang="ru" operationId="o1" summary="Обновлён тариф КАСКО" clientName="Claude" links={[{ label: 'Тариф', href: '/tariffs/1' }]}/><ui.MCPUndoBanner lang="ru" operationId="o2" summary="Обновлён тариф КАСКО" undone/></div>,
 'empty-state': () => <ui.EmptyState title="Чатов пока нет" description="Задайте первый вопрос — чат появится здесь."/>,
 'loading': () => <div class="space-y-6"><ui.LoadingSpinner message="Загрузка"/><ui.SessionSkeleton count={3}/><ui.CompactionDoodle title="Сжимаем историю" subtitle="Это займёт несколько секунд"/></div>,
 'session-items': () => <div class="w-64">{data.sessions.slice(0, 6).map((item, index) => <ui.SessionItem session={item} isActive={index === 0} onSelect={noop} onRename={noop} onPin={noop} onArchive={noop}/>)}</div>,
 'avatars': () => <div class="flex items-center gap-4">{(['xs', 'sm', 'md', 'lg'] as const).map(size => <ui.UserAvatar firstName="Дилноза" lastName="Каримова" size={size}/>)}<ui.AvatarStack users={data.users} max={3} size="xs" onClick={noop}/><ui.AvatarStack users={data.users} max={2}/></div>,
 'search': () => <div class="max-w-xs space-y-3"><ui.SearchInput value="" onChange={noop} placeholder="Поиск по чатам"/><ui.SearchInput value="ОСАГО" onChange={noop}/></div>,
 'error-boundary': () => <div class="relative"><ui.DefaultErrorContent error={new Error('x is undefined')} onReset={noop}/></div>,
 'markdown': () => <div class="prose"><ui.MarkdownRenderer content={data.markdown}/></div>,
 'confirm': () => <ui.ConfirmModal isOpen isDanger title="Архивировать чат?" message="Чат можно вернуть из раздела «Архивные чаты»." confirmText="Архивировать" onConfirm={noop} onCancel={noop}/>,
 'image': () => <ui.ImageModal isOpen onClose={noop} attachment={data.attachments[0] as never} allAttachments={[data.attachments[0], data.attachments[0]] as never} currentIndex={0} onNavigate={noop}/>,
 'members': () => <ui.SessionMembersModal isOpen sessionId="s1" dataSource={source} onClose={noop}/>,
};
const overlays = new Set(['confirm', 'image', 'members', 'question-form']);
function Parts() {
 const names = only ? [only] : Object.keys(parts).filter(name => !overlays.has(name));
 return <ui.ChatSessionProvider dataSource={source}><div class="gallery"><For each={names}>{name => <section class="gallery-item" data-gallery={name}><h6>{name}</h6>{parts[name]()}</section>}</For></div></ui.ChatSessionProvider>;
}
function Gallery() { return <ui.IotaContextProvider context={context}>{screen ? <Screen/> : <Parts/>}</ui.IotaContextProvider>; }

mountSolidClientRoute({
 root: app, portals: document.getElementById('portals')!, component: Gallery, props: {},
 context: { bootstrapVersion: CLIENT_BOOTSTRAP_VERSION, protocolVersion: SDK_IDENTITY.protocolVersion, sdkReleaseVersion: SDK_IDENTITY.releaseVersion, sdkCommit: SDK_IDENTITY.sourceCommit, initial: {}, theme },
});
