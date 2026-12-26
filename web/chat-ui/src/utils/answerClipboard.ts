/** Builds what an answer puts on the clipboard: formatted HTML with real tables, and the same in plain words. */
import { unified } from 'unified';
import rehypeStringify from 'rehype-stringify';
import type { ChartData, Citation } from '../types';
import { chartModel, pointText, valueFormatter } from './chartOptions';
import { type AstNode, markdownPipeline, nodeClasses, nodeText, prepareMarkdown, readCodeBlock } from './markdownTree';
import { safeUrl } from './safeUrl';
import type { CopiedTable } from './tableCopy';
import type { ClipboardContent } from './writeClipboard';
export interface CopiedAnswer {
    charts?: ChartData[];
    tables?: CopiedTable[];
    content?: string;
    citations?: Citation[];
}
export interface CopyWords {
    locale: string;
    sources: string;
    source: (n: number) => string;
    chart: string;
    otherSlices: string;
}
const serializer = unified().use(rehypeStringify);
const CELL = 'border:1px solid #bfbfbf;padding:3px 8px;vertical-align:top';
const CODE = 'font-family:Consolas,Menlo,monospace';
const BLOCKS = new Set(['p', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'ul', 'ol', 'blockquote', 'pre', 'table', 'hr', 'div', 'section']);
const textNode = (value: string): AstNode => ({ type: 'text', value });
const element = (tagName: string, children: Array<AstNode | string>, properties: Record<string, unknown> = {}): AstNode => ({ type: 'element', tagName, properties, children: children.map((child) => typeof child === 'string' ? textNode(child) : child) });
/** A link works outside the page only with its full address. Links within the answer have nowhere to go there. */
function absoluteLink(href: unknown): string | undefined {
    const value = typeof href === 'string' ? href.trim() : '';
    if (!value || value.startsWith('#'))
        return undefined;
    if (/^mailto:/i.test(value))
        return value;
    const url = safeUrl(value) && new URL(value, window.location.href);
    return url && /^https?:$/.test(url.protocol) ? url.href : undefined;
}
const link = (text: string, href: unknown): AstNode => {
    const url = absoluteLink(href);
    return url ? element('a', [text], { href: url }) : textNode(text);
};
/** Excel would turn a policy, phone or tax number into 1,2E+13 and drop its leading zeros. */
const KEEP_DIGITS = ';mso-number-format:"\\@"';
function tableNode(headers: Array<{ text: string; numeric: boolean }>, rows: Array<Array<AstNode | string>>): AstNode {
    const digits = (index: number, [child]: Array<AstNode | string>) => !headers[index]?.numeric && /^\+?\d+$/.test(typeof child === 'string' ? child : nodeText(child)) ? KEEP_DIGITS : '';
    const cell = (tag: string, index: number, children: Array<AstNode | string>) => element(tag, children, { style: `${CELL};text-align:${headers[index]?.numeric ? 'right' : 'left'}${digits(index, children)}` });
    return element('table', [
        element('thead', [element('tr', headers.map((header, index) => cell('th', index, [header.text])))]),
        element('tbody', rows.map((row) => element('tr', row.map((value, index) => cell('td', index, [value]))))),
    ], { style: 'border-collapse:collapse' });
}
const heading = (text: string) => element('p', [element('strong', [text])]);
const resultTable = (table: CopiedTable): AstNode[] => [
    ...(table.title ? [heading(table.title)] : []),
    tableNode(table.columns.map((column) => ({ text: column.header, numeric: column.numeric })), table.rows.map((row) => row.map((cell) => link(cell.text, cell.href)))),
    ...table.notes.map((note) => element('p', [element('em', [note])])),
];
function chartTable(data: ChartData, words: CopyWords): AstNode[] {
    const model = chartModel(data, words.locale, words.otherSlices);
    const exact = valueFormatter(model, words.locale);
    const length = Math.max(0, ...model.series.map((series) => series.data.length));
    if (length === 0)
        return [];
    const rows = Array.from({ length }, (_, index) => [model.labels[index] ?? String(index + 1), ...model.series.map((series) => pointText(series.data[index], exact, ''))]);
    return [heading(data.title || words.chart), tableNode([{ text: '', numeric: false }, ...model.series.map((series) => ({ text: series.name, numeric: true }))], rows)];
}
const SYMBOLS: Record<string, string> = { cdot: '·', times: '×', div: '÷', pm: '±', le: '≤', leq: '≤', ge: '≥', geq: '≥', ne: '≠', neq: '≠', approx: '≈', sum: 'Σ', Sigma: 'Σ', Delta: 'Δ', infty: '∞', to: '→', rightarrow: '→', quad: ' ', qquad: ' ', left: '', right: '' };
const RAISED: Record<string, string> = Object.fromEntries([...'0123456789-n'].map((sign, index) => [sign, [...'⁰¹²³⁴⁵⁶⁷⁸⁹⁻ⁿ'][index]]));
/** An exponent without a raised form keeps its brackets: «x^ab» would not say where it ends. */
const exponent = (text: string) => /^[\d\-n]+$/.test(text) ? [...text].map((sign) => RAISED[sign]).join('') : text.length > 1 ? `^(${text})` : `^${text}`;
/** A formula has no plain form everywhere, so its source is brought close to what is read aloud. */
export function readableMath(source: string): string {
    let math = source.replace(/\{,\}/g, ',').replace(/\\[,;:! ]/g, ' ').replace(/\\(?:text|mathrm|mathbf|operatorname|textbf)\s*\{([^{}]*)\}/g, '$1').replace(/\^\{([\d\-n]+)\}/g, (_all, power: string) => exponent(power));
    const fraction = /\\[dt]?frac\s*\{([^{}]*)\}\s*\{([^{}]*)\}/g;
    const group = (part: string) => /[\s+\-·×]/.test(part.trim()) ? `(${part.trim()})` : part.trim();
    for (let depth = 0; depth < 5 && math.search(fraction) >= 0; depth += 1)
        math = math.replace(fraction, (_all, top: string, bottom: string) => `${group(top)} / ${group(bottom)}`);
    math = math.replace(/\\([a-zA-Z]+)/g, (_all, name: string) => SYMBOLS[name] ?? name).replace(/\\(.)/g, '$1').replace(/\^(\d)/g, (_all, power: string) => exponent(power));
    for (let depth = 0; depth < 5 && /\{[^{}]*\}/.test(math); depth += 1)
        math = math.replace(/(\^?)\{([^{}]*)\}/g, (_all, raised: string, inner: string) => raised ? exponent(inner.trim()) : inner);
    return math.replace(/[{}]/g, '').replace(/\s+/g, ' ').trim();
}
const isMath = (node: AstNode) => nodeClasses(node).split(' ').includes('language-math');
const only = (properties: Record<string, unknown> | undefined, ...names: string[]) => Object.fromEntries(names.filter((name) => properties?.[name] !== undefined && properties[name] !== null).map((name) => [name, properties![name]]));
/** Leaves only what survives outside the chat: no classes, ids or in-page links. */
function outside(nodes: AstNode[], words: CopyWords): AstNode[] {
    const nested = (node: AstNode) => outside(node.children ?? [], words);
    return nodes.flatMap((node): AstNode[] => {
        if (node.type === 'text')
            return [textNode(node.value ?? '')];
        const properties = node.properties;
        switch (node.tagName) {
            case undefined:
                return [];
            case 'pre': {
                const code = node.children?.find((child) => child.tagName === 'code');
                if (code && isMath(code))
                    return [element('p', [readableMath(nodeText(code))])];
                const block = readCodeBlock(node);
                return block.chart ? chartTable(block.chart, words) : [element('pre', [block.value], { style: `${CODE};white-space:pre-wrap` })];
            }
            case 'code':
                return isMath(node) ? [textNode(readableMath(nodeText(node)))] : [element('code', [nodeText(node)], { style: CODE })];
            case 'a': {
                if (properties?.dataFootnoteBackref !== undefined)
                    return [];
                const href = absoluteLink(properties?.href);
                if (href)
                    return [element('a', nested(node), { href })];
                return properties?.dataFootnoteRef !== undefined ? [textNode(`[${nodeText(node)}]`)] : nested(node);
            }
            case 'img': {
                const text = String(properties?.alt ?? '').trim();
                return text || absoluteLink(properties?.src) ? [link(text || absoluteLink(properties?.src)!, properties?.src)] : [];
            }
            case 'input':
                return [textNode(properties?.checked ? '☑' : '☐')];
            case 'h2':
                return nodeClasses(node).includes('sr-only') ? [] : [element('h2', nested(node))];
            case 'table':
                return [element('table', nested(node), { style: 'border-collapse:collapse' })];
            case 'th':
            case 'td':
                return [element(node.tagName, nested(node), { style: `${CELL};text-align:${String(properties?.align ?? 'left')}` })];
            default:
                return [element(node.tagName, nested(node), only(properties, 'start', 'colSpan', 'rowSpan'))];
        }
    });
}
function inlineText(node: AstNode): string {
    if (node.type === 'text')
        return (node.value ?? '').replace(/\s*\n\s*/g, ' ');
    if (node.tagName === 'br')
        return '\n';
    const text = (node.children ?? []).map(inlineText).join('');
    const href = node.tagName === 'a' ? String(node.properties?.href) : '';
    const bare = (value: string) => value.replace(/^(mailto:|https?:\/\/)/i, '').replace(/\/$/, '');
    return href && bare(href) !== bare(text.trim()) ? `${text} (${href})` : text;
}
const tidy = (text: string) => text.replace(/[\u00a0\u202f]/g, ' ').replace(/[^\S\n]*\n[^\S\n]*/g, '\n').trim();
const rowsOf = (node: AstNode): AstNode[] => node.tagName === 'tr' ? [node] : (node.children ?? []).flatMap(rowsOf);
function blockText(node: AstNode): string[] {
    const children = node.children ?? [];
    switch (node.tagName) {
        case 'hr':
            return [];
        case 'pre':
            return [nodeText(node)];
        case 'table':
            // An address in every cell would bury the values, so links stay in the HTML only.
            return [rowsOf(node).map((row) => (row.children ?? []).filter((cell) => cell.type === 'element').map((cell) => tidy(nodeText(cell)).replace(/\s+/g, ' ') || (cell.tagName === 'td' ? '—' : '')).join('\t')).join('\n')];
        case 'ul':
        case 'ol': {
            const first = Number(node.properties?.start ?? 1);
            return [children.filter((child) => child.tagName === 'li').map((item, index) => {
                    const marker = node.tagName === 'ol' ? `${first + index}. ` : /^\s*[☐☑]/.test(nodeText(item)) ? '' : '• ';
                    return marker + blocksText(item.children ?? []).join('\n').replace(/\n/g, '\n  ');
                }).join('\n')];
        }
        case 'blockquote':
        case 'div':
        case 'section':
            return blocksText(children);
        default:
            return [tidy(children.map(inlineText).join(''))];
    }
}
function blocksText(nodes: AstNode[]): string[] {
    const blocks: string[] = [];
    let line = '';
    const flush = () => {
        blocks.push(tidy(line));
        line = '';
    };
    for (const node of nodes) {
        if (node.tagName && BLOCKS.has(node.tagName)) {
            flush();
            blocks.push(...blockText(node));
        }
        else {
            line += inlineText(node);
        }
    }
    flush();
    return blocks.filter((block) => block.trim() !== '');
}
const toHtml = (nodes: AstNode[]) => String(serializer.stringify({ type: 'root', children: nodes } as never));
/** Charts, tables, text and sources in the order they are shown. */
export function answerClipboard(answer: CopiedAnswer, words: CopyWords): ClipboardContent {
    const text = answer.content?.trim() ? (markdownPipeline.runSync(markdownPipeline.parse(prepareMarkdown(answer.content, answer.citations))) as unknown as AstNode).children ?? [] : [];
    const sources = answer.citations ?? [];
    const nodes = [
        ...(answer.charts ?? []).flatMap((chart) => chartTable(chart, words)),
        ...(answer.tables ?? []).flatMap(resultTable),
        ...outside(text, words),
        ...(sources.length ? [heading(words.sources), element('ol', sources.map((source, index) => element('li', [link(source.title || words.source(index + 1), source.url)])))] : []),
    ];
    return { html: toHtml(nodes), text: blocksText(nodes).join('\n\n') };
}
/** One table on its own. Its plain text is the caller's: a spreadsheet wants bare numbers there. */
export const tableHtml = (table: CopiedTable) => toHtml(resultTable(table));
