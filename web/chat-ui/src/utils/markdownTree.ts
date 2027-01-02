/** Markdown of an answer as a sanitized HTML tree. The screen and the clipboard read the same one. */
import { unified } from 'unified';
import remarkParse from 'remark-parse';
import remarkGfm from 'remark-gfm';
import remarkMath from 'remark-math';
import remarkRehype from 'remark-rehype';
import rehypeSanitize from 'rehype-sanitize';
import type { Citation } from '../types';
import { parseChartDataFromJsonString } from './chartSpec';
import { processCitations } from './citationProcessor';
import { normalizeLatexDelimiters } from './markdownMath';
export interface AstNode {
    type: string;
    tagName?: string;
    value?: string;
    children?: AstNode[];
    properties?: Record<string, unknown>;
}
export const markdownPipeline = unified().use(remarkParse).use(remarkGfm).use(remarkMath).use(remarkRehype).use(rehypeSanitize).freeze();
export const prepareMarkdown = (content: string, citations?: Citation[] | null) => normalizeLatexDelimiters(processCitations(content, citations).content);
export function nodeText(node: AstNode): string { return node.value ?? node.children?.map(nodeText).join('') ?? ''; }
export const nodeClasses = (node: AstNode) => String((node.properties?.className as string[] | undefined)?.join(' ') ?? '');
/** The language and text of a fenced block, and the chart it describes, if any. */
export function readCodeBlock(pre: AstNode) {
    const code = pre.children?.find((node) => node.tagName === 'code') ?? pre;
    const language = /language-([\w+-]+)/.exec(nodeClasses(code))?.[1] ?? 'text';
    const value = nodeText(code).replace(/\n$/, '');
    const chart = language === 'chart' || (language === 'json' && value.includes('"chartType"')) ? parseChartDataFromJsonString(value, 'Chart') : null;
    return { language, value, chart };
}
