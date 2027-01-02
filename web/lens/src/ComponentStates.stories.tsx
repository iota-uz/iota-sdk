import type { Action, DashboardDocument, Formula, Frame, LayoutGroup, LayoutRow, Panel, TableColumn } from './contract'
import { LensDashboard } from './LensDashboard'
import './styles.css'

// The same components under the data a board actually meets: names of one word
// and of a paragraph, amounts of twelve digits beside a bare zero, refunds
// below zero, one row, no rows and thirty rows. A component is finished when
// every one of these reads as if it had been laid out for it.

type PanelExtra = Partial<Pick<Panel, 'info' | 'total' | 'columns' | 'presentation' | 'table' | 'actions' | 'semantics'>>

const money = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 0 } as const
const moneyCompact = { kind: 'money', currency: 'UZS', minorUnits: false, precision: 2, compact: true } as const
const count = { kind: 'number', minorUnits: false, precision: 0 } as const
const percent = { kind: 'percent', minorUnits: false, precision: 1 } as const

const names = [
  'Авто',
  'Имущество физических лиц',
  'Страхование гражданской ответственности перевозчиков опасных грузов при международных перевозках',
  'Путешествия',
  'Грузы',
  'Ответственность работодателя',
  'Спецтехника',
]
const cases = [18_231, 1_204, 96, 12, 2, 1, 0]
const paid = [48_210_554_120, 1_970_200_000, 312_400_500, 4_310_000, 45_000, -1_250_000, 0]
const reserve = [9_120_000_000, 640_000_000, 118_000_000, 900_000, 0, 0, 0]

const open: Action = {
  kind: 'navigate_to_leaf', urlTemplate: '/records/{id}',
  params: [{ name: 'id', source: { kind: 'field', name: 'id' } }], payload: {}, preserveQuery: true,
}
const formula = (key: string, label: string): Formula => ({
  latex: String.raw`\htmlData{var=r}{r} = \frac{\htmlData{var=a}{a}}{\htmlData{var=b}{b}}`,
  alt: `${label}: выплаты, делённые на обращения`,
  variables: [
    { key: 'r', label, ref: { kind: 'field', name: key } },
    { key: 'a', label: 'Выплачено', ref: { kind: 'field', name: 'paid' }, source: 'Журнал выплат' },
    { key: 'b', label: 'Обращения', ref: { kind: 'field', name: 'cases' }, source: 'Журнал обращений' },
  ],
})

const wideColumns: TableColumn[] = [
  { field: 'name', label: 'Продукт', cell: { kind: 'plain' }, clamp: 2 },
  { field: 'cases', label: 'Обращения', align: 'right', cell: { kind: 'bar' }, action: open, affordance: 'quiet', group: 'Обращения' },
  { field: 'share', label: 'Доля', align: 'right', cell: { kind: 'plain' }, group: 'Обращения' },
  { field: 'paid', label: 'Выплачено', align: 'right', cell: { kind: 'plain' }, action: open, affordance: 'quiet', group: 'Деньги' },
  { field: 'average', label: 'Средняя выплата на обращение', align: 'right', cell: { kind: 'plain' }, formula: formula('average', 'Средняя выплата'), group: 'Деньги' },
  { field: 'reserve', label: 'Резерв', align: 'right', cell: { kind: 'plain' }, group: 'Деньги' },
  { field: 'ratio', label: 'Убыточность, %', align: 'right', cell: { kind: 'plain', toneField: 'tone' }, formula: formula('ratio', 'Убыточность'), group: 'Качество' },
  { field: 'days', label: 'Средний срок рассмотрения, дн.', align: 'right', cell: { kind: 'plain' }, group: 'Качество', hidden: true },
  { field: 'reopened', label: 'Повторно открыто', align: 'right', cell: { kind: 'plain' }, group: 'Качество', hidden: true },
]
const wideFrame: Frame = {
  columns: [
    { name: 'id', type: 'string' }, { name: 'name', type: 'string' }, { name: 'cases', type: 'number' }, { name: 'share', type: 'number' },
    { name: 'paid', type: 'number' }, { name: 'average', type: 'number' }, { name: 'reserve', type: 'number' }, { name: 'ratio', type: 'number' },
    { name: 'days', type: 'number' }, { name: 'reopened', type: 'number' }, { name: 'tone', type: 'string' },
  ],
  rows: [
    ...names.map((name, i) => [
      String(i), name, cases[i]!, (cases[i]! / 19_546) * 100, paid[i]!, cases[i] ? Math.round(paid[i]! / cases[i]) : null, reserve[i]!,
      [104.2, 38.1, 12, 3.4, 0, null, null][i], [14, 9, 31, 2, 1, 0, null][i], [120, 4, 0, 0, 0, 0, 0][i], i === 0 ? 'neg' : '',
    ]),
    ['total', 'Итого', 19_546, 100, 50_496_009_620, 2_583_445, 9_878_900_000, 71.4, 13, 124, ''],
  ],
}
const wideTable = (id: string, title: string, extra: PanelExtra = {}): Panel => ({
  id, title, kind: 'table', semantics: 'evidence', frame: id,
  encoding: { id: 'id', label: 'name', value: 'paid' },
  format: { cases: count, share: percent, paid: money, average: money, reserve: money, ratio: percent, days: count, reopened: count },
  columns: wideColumns, presentation: { pinnedBottomIds: ['total'] }, table: { searchable: true }, terminal: true, actions: [],
  ...extra,
} as Panel)

function board(id: string, panels: Panel[], frames: Record<string, Frame>, rows: LayoutRow[]): DashboardDocument {
  return {
    version: '1.0.0', snapshotId: id,
    meta: { dashboardId: id, title: 'Состояния компонентов', generatedAt: '2026-07-22T00:00:00Z', locale: 'ru' },
    header: { title: 'Состояния компонентов' },
    layout: { rows }, panels, frames,
    drill: { inlineDepth: 0, edges: {} }, perspectives: [], endpoints: {}, i18n: {}, theme: { palette: {}, series: {} },
  }
}
const row = (...panels: Array<[Panel, number, LayoutGroup[]?]>): LayoutRow => ({
  panels: panels.map(([panel, span, groups]) => ({ panelId: panel.id, span, ...(groups ? { groups } : {}) })),
})
const Board = (props: { document: DashboardDocument }) => <LensDashboard initialDocument={props.document} locale="ru" theme="auto" />

const main = wideTable('wide', 'Показатели по продуктам')
const signed = wideTable('signed', 'Изменение к прошлому году', {
  columns: [
    { field: 'name', label: 'Продукт', cell: { kind: 'plain' }, clamp: 2 },
    { field: 'paid', label: 'Изменение выплат', align: 'right', cell: { kind: 'bar' } },
  ],
  table: undefined,
})
const signedFrame: Frame = {
  columns: wideFrame.columns,
  rows: names.map((name, i) => [String(i), name, 0, 0, [3_200_000_000, -1_900_000_000, 210_000_000, -4_000_000, 0, null, 12_000][i], 0, 0, 0, 0, 0, '']),
}
const one = wideTable('one', 'Одна запись', { columns: wideColumns.slice(0, 4), presentation: undefined, table: undefined })
const none = wideTable('none', 'Нет записей', { columns: wideColumns.slice(0, 4), presentation: undefined, table: undefined })
const textual: Panel = {
  id: 'textual', title: 'Классы и причины', kind: 'table', semantics: 'evidence', frame: 'textual',
  encoding: { id: 'code', label: 'name' }, format: { cases: count, paid: money, reserve: money }, terminal: true, actions: [],
  columns: [
    { field: 'code', label: 'Код', cell: { kind: 'plain' } },
    { field: 'name', label: 'Класс', cell: { kind: 'plain' } },
    { field: 'reason', label: 'Основание', cell: { kind: 'plain' } },
    { field: 'cases', label: 'Обращения', align: 'right', cell: { kind: 'plain' } },
    { field: 'paid', label: 'Выплачено', align: 'right', cell: { kind: 'plain' } },
    { field: 'reserve', label: 'Резерв', align: 'right', cell: { kind: 'plain' } },
  ],
}
const textualFrame: Frame = {
  columns: [
    { name: 'code', type: 'string' }, { name: 'name', type: 'string' }, { name: 'reason', type: 'string' },
    { name: 'cases', type: 'number' }, { name: 'paid', type: 'number' }, { name: 'reserve', type: 'number' },
  ],
  rows: names.map((name, i) => [`${i + 1}.0${i}`, name, i % 2 ? 'Не распределено' : 'Повреждение имущества третьих лиц при исполнении договора', cases[i]!, paid[i]!, reserve[i]!]),
}

/** Tables: mixed names, twelve digits beside a zero, a pinned total, signed bars, one row and none. */
export const Tables = () => (
  <Board document={board('states-tables', [main, signed, textual, one, none], {
    wide: wideFrame, signed: signedFrame, textual: textualFrame,
    one: { columns: wideFrame.columns, rows: [wideFrame.rows[2]!] }, none: { columns: wideFrame.columns, rows: [] },
  }, [row([main, 12]), row([signed, 6], [textual, 6]), row([one, 6], [none, 6])])} />
)

const stat = (id: string, title: string, caption?: string, format: Panel['format'][string] = moneyCompact, extra: PanelExtra = {}): Panel => ({
  id, title, kind: 'stat', semantics: 'series', frame: id, encoding: { value: 'value' }, format: { value: format }, caption, terminal: true, actions: [], ...extra,
} as Panel)
const statFrame = (value: unknown): Frame => ({ columns: [{ name: 'value', type: 'number' }], rows: [[value]] })
const lone = stat('lone', 'Средняя выплата на оплаченное обращение', 'Сумма выплат, делённая на число обращений, по которым деньги уже ушли получателю', money, { actions: [open] })
const big = stat('big', 'Выплачено', undefined, money)
const long = stat('long', 'Заявленный ущерб по обращениям, решение по которым ещё не принято', 'По всем продуктам')
const zero = stat('zero', 'Регрессы', 'Нет поступлений за период')
const negative = stat('negative', 'Технический результат', undefined, moneyCompact)
const missing = stat('missing', 'Убыточность', 'Нет заработанной премии', percent)
const tiny = stat('tiny', 'Повторно', undefined, count)
const strip = [stat('k1', 'Заявлено'), stat('k2', 'Ожидают решения дольше установленного срока', 'Старше 15 дней', count), stat('k3', 'Выплачено'), stat('k4', 'Отказы', undefined, count), stat('k5', 'Резерв', 'На конец периода')]
const stripGroup: LayoutGroup = { id: 'strip', kind: 'metrics', layout: 'columns', span: 12 }

/** KPI cards: alone on a row, side by side, in a strip; huge, tiny, zero, negative and absent values. */
export const Stats = () => (
  <Board document={board('states-stats', [lone, big, long, zero, negative, missing, tiny, ...strip], {
    lone: statFrame(3_482_115), big: statFrame(1_248_210_554_120), long: statFrame(98_214_000_000), zero: statFrame(0),
    negative: statFrame(-4_120_000_000), missing: statFrame(null), tiny: statFrame(3),
    k1: statFrame(98_214_000_000), k2: statFrame(18_231), k3: statFrame(48_210_554_120), k4: statFrame(0), k5: statFrame(null),
  }, [row([lone, 12]), row([big, 4], [long, 4], [zero, 4]), row([negative, 6], [missing, 3], [tiny, 3]), { panels: strip.map((panel) => ({ panelId: panel.id, span: 1, groups: [stripGroup] })) }])} />
)

const part = (id: string, title: string, kind: Panel['kind'], format: Panel['format'][string], extra: PanelExtra = {}): Panel => ({
  id, title, kind, semantics: 'partition', frame: id,
  encoding: kind === 'donut' ? { id: 'id', label: 'name', value: 'value' } : { id: 'id', category: 'name', value: 'value' },
  format: { value: format }, presentation: kind === 'donut' ? { legend: 'below' } : undefined, terminal: true, actions: [open], ...extra,
} as Panel)
const partFrame = (values: unknown[], labels = names): Frame => ({
  columns: [{ name: 'id', type: 'string' }, { name: 'name', type: 'string' }, { name: 'value', type: 'number' }],
  rows: labels.map((name, i) => [String(i), name, values[i] ?? 0]),
})
const many = Array.from({ length: 24 }, (_, i) => `${names[i % names.length]!} ${i + 1}`)
const donutCount = part('donut-count', 'Обращения по продуктам', 'donut', count)
const barPaid = part('bar-paid', 'Выплаты по продуктам', 'hbar', moneyCompact)
const donutMany = part('donut-many', 'Двадцать четыре продукта', 'donut', count)
const barMany = part('bar-many', 'Выплаты, двадцать четыре продукта', 'hbar', moneyCompact)
const donutTwo = part('donut-two', 'Два исхода', 'donut', count)
const donutZero = part('donut-zero', 'Всё по нулям', 'donut', count)
const donutOne = part('donut-one', 'Один продукт', 'donut', count)

/** Part-to-whole charts: dominant and vanishing shares, a refund, two dozen names, two, one and nothing. */
export const Charts = () => (
  <Board document={board('states-charts', [donutCount, barPaid, donutMany, barMany, donutTwo, donutOne, donutZero], {
    'donut-count': partFrame(cases), 'bar-paid': partFrame(paid),
    'donut-many': partFrame(many.map((_, i) => 900 - i * 34), many), 'bar-many': partFrame(many.map((_, i) => 9e9 / (i + 1)), many),
    'donut-two': partFrame([812, 97], ['Выплата', 'Отказ в выплате по условиям договора']), 'donut-one': partFrame([12], ['Авто']), 'donut-zero': partFrame([0, 0], ['Авто', 'Грузы']),
  }, [row([donutCount, 6], [barPaid, 6]), row([donutMany, 6], [barMany, 6]), row([donutTwo, 4], [donutOne, 4], [donutZero, 4])])} />
)

const tab = (id: string, name: string): LayoutGroup => ({ id, kind: 'tabs', span: 12, tab: name })
const singleA = part('tab-a', 'Количество', 'donut', count)
const singleB = part('tab-b', 'Суммы', 'hbar', moneyCompact)
const pairA = part('pair-a', 'Заявлено по месяцам', 'bar', count, { semantics: 'series', actions: [] })
const pairB = part('pair-b', 'Выплачено по месяцам', 'bar', moneyCompact, { semantics: 'series', actions: [] })
const pairC = wideTable('pair-c', 'Таблица', { columns: wideColumns.slice(0, 4), table: undefined })
const months = ['Янв', 'Фев', 'Мар', 'Апр', 'Май', 'Июн']

/** Tab groups: a tab that names its only panel, and a tab that holds several. */
export const Tabs = () => (
  <Board document={board('states-tabs', [singleA, singleB, pairA, pairB, pairC], {
    'tab-a': partFrame(cases), 'tab-b': partFrame(paid), 'pair-a': partFrame([120, 94, 0, 180, 211, 160], months), 'pair-b': partFrame([1.2e9, 9e8, 0, 2.4e9, 3e9, 1.1e9], months), 'pair-c': wideFrame,
  }, [
    row([singleA, 12, [tab('single', 'Количество')]], [singleB, 12, [tab('single', 'Суммы')]]),
    row([pairA, 6, [tab('pair', 'По месяцам')]], [pairB, 6, [tab('pair', 'По месяцам')]], [pairC, 12, [tab('pair', 'По продуктам и всем линиям бизнеса')]]),
  ])} />
)

const titled = (name: string, label: string): LayoutGroup => ({ ...tab(`titled-${label}`, name), label })
const note = 'Считается по дате регистрации обращения.'
const totalled = part('titled-total', 'Выручка', 'bar', money, { semantics: 'series', actions: [], info: note, total: 49_497_514_120 })
const totalledB = part('titled-total-b', 'Количество', 'bar', count, { semantics: 'series', actions: [], total: 34 })
const noted = wideTable('titled-note', 'Полисы', { columns: wideColumns.slice(0, 4), table: undefined, info: note })
const notedB = wideTable('titled-note-b', 'Премия', { columns: wideColumns.slice(0, 4), table: undefined })
const searched = wideTable('titled-search', 'Продукты', { info: note })
const searchedB = wideTable('titled-search-b', 'Регионы')
const longTitle = names[2]!

/** Tab groups with a title of their own: a total, a note, a search field and a bare control beside the switch. */
export const TitledTabs = () => (
  <Board document={board('states-titled-tabs', [totalled, totalledB, noted, notedB, searched, searchedB], {
    'titled-total': partFrame([48_210_554_120, 970_200_000, 0, 312_400_500, 4_310_000, 45_000], months), 'titled-total-b': partFrame([12, 9, 0, 4, 8, 1], months),
    'titled-note': wideFrame, 'titled-note-b': wideFrame, 'titled-search': wideFrame, 'titled-search-b': wideFrame,
  }, [
    row([totalled, 12, [titled('Выручка', 'Динамика по дням')]], [totalledB, 12, [titled('Количество', 'Динамика по дням')]]),
    row([noted, 12, [titled('Полисы', longTitle)]], [notedB, 12, [titled('Премия', longTitle)]]),
    row([searched, 12, [titled('Продукты', 'Показатели')]], [searchedB, 12, [titled('Регионы', 'Показатели')]]),
  ])} />
)
