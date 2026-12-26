/**
 * File Utilities
 * Validation, conversion, and formatting for file attachments
 */
import { formatBytes } from './format';
const MAX_FILE_SIZE_BYTES = 20 * 1024 * 1024; // 20MB
const ALLOWED_MIME_TYPES = new Set<string>([
    'image/jpeg',
    'image/jpg',
    'image/png',
    'image/gif',
    'image/webp',
    'application/pdf',
    'application/msword',
    'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    'application/vnd.ms-excel',
    'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    'text/csv',
    'text/tab-separated-values',
    'text/plain',
    'text/markdown',
    'application/json',
    'application/xml',
    'text/xml',
    'application/yaml',
    'text/yaml',
    'application/x-yaml',
    'text/x-yaml',
    'text/log',
]);
const ALLOWED_EXTENSIONS = new Set<string>([
    '.png',
    '.jpg',
    '.jpeg',
    '.gif',
    '.webp',
    '.pdf',
    '.doc',
    '.docx',
    '.xls',
    '.xlsx',
    '.csv',
    '.tsv',
    '.txt',
    '.md',
    '.json',
    '.xml',
    '.yaml',
    '.yml',
    '.log',
]);
export const ATTACHMENT_ACCEPT_ATTRIBUTE = Array.from(ALLOWED_EXTENSIONS).join(',');
export function isImageMimeType(mimeType: string): boolean {
    return mimeType.toLowerCase().startsWith('image/');
}
export type AttachmentErrorCode = 'type' | 'size' | 'count' | 'read';
/** Carries a code so the interface can show its own localized text instead of `message`. */
export class AttachmentError extends Error {
    constructor(readonly code: AttachmentErrorCode, message: string, readonly params: Record<string, string | number> = {}) {
        super(message);
        this.name = 'AttachmentError';
    }
}
const ATTACHMENT_ERROR_KEYS: Record<AttachmentErrorCode, string> = {
    type: 'BiChat.Attachment.ErrorType',
    size: 'BiChat.Attachment.ErrorSize',
    count: 'BiChat.Attachment.ErrorCount',
    read: 'BiChat.Attachment.ErrorRead',
};
export function attachmentErrorText(error: unknown, t: (key: string, params?: Record<string, string | number>) => string): string {
    return error instanceof AttachmentError ? t(ATTACHMENT_ERROR_KEYS[error.code], error.params) : t('BiChat.Attachment.InvalidFile');
}
/**
 * Validates a file against size and type constraints
 * @throws Error if validation fails
 */
export function validateAttachmentFile(file: File, maxSizeBytes: number = MAX_FILE_SIZE_BYTES): void {
    const mimeType = file.type.toLowerCase();
    const fileName = file.name || 'file';
    const extensionMatch = /\.(\w+)$/.exec(fileName.toLowerCase());
    const extension = extensionMatch ? `.${extensionMatch[1]}` : '';
    const mimeAllowed = mimeType !== '' && ALLOWED_MIME_TYPES.has(mimeType);
    const extensionAllowed = extension !== '' && ALLOWED_EXTENSIONS.has(extension);
    if (!mimeAllowed && !extensionAllowed) {
        throw new AttachmentError('type', `Invalid file type: ${mimeType || extension || 'unknown'}`, { name: fileName });
    }
    if (file.size > maxSizeBytes) {
        const sizeMB = (file.size / 1024 / 1024).toFixed(1);
        const maxSizeMB = (maxSizeBytes / 1024 / 1024).toFixed(0);
        throw new AttachmentError('size', `File too large: ${sizeMB}MB exceeds ${maxSizeMB}MB limit`, { name: fileName, max: maxSizeMB });
    }
}
/**
 * Backward-compatible image validator used by older components/stories.
 */
export function validateImageFile(file: File, maxSizeBytes: number = MAX_FILE_SIZE_BYTES): void {
    validateAttachmentFile(file, maxSizeBytes);
    if (!isImageMimeType(file.type)) {
        throw new AttachmentError('type', `Invalid file type: ${file.type}. Only image files are allowed.`, { name: file.name });
    }
}
/**
 * Encode an ArrayBuffer to a base64 string.
 */
function encodeArrayBuffer(buffer: ArrayBuffer): string {
    const bytes = new Uint8Array(buffer);
    const chunkSize = 0x8000;
    let binary = '';
    for (let i = 0; i < bytes.length; i += chunkSize) {
        const chunk = bytes.subarray(i, i + chunkSize);
        binary += String.fromCharCode(...chunk);
    }
    return btoa(binary);
}
function readWithFileReaderArrayBuffer(file: File): Promise<ArrayBuffer> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => {
            if (reader.result instanceof ArrayBuffer) {
                resolve(reader.result);
                return;
            }
            reject(new Error('Unexpected reader result'));
        };
        reader.onerror = () => reject(reader.error ?? new Error('FileReader failed'));
        reader.onabort = () => reject(new Error('File read was aborted'));
        reader.readAsArrayBuffer(file);
    });
}
function readWithFileReaderDataUrl(file: File): Promise<string> {
    return new Promise((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => {
            if (typeof reader.result === 'string') {
                resolve(reader.result);
                return;
            }
            reject(new Error('Unexpected reader result'));
        };
        reader.onerror = () => reject(reader.error ?? new Error('FileReader failed'));
        reader.onabort = () => reject(new Error('File read was aborted'));
        reader.readAsDataURL(file);
    });
}
async function readFileBuffer(file: File): Promise<ArrayBuffer> {
    try {
        return await new Response(file).arrayBuffer();
    }
    catch {
        // Fall through to native/file-reader strategies for drag/drop edge cases.
    }
    try {
        return await file.arrayBuffer();
    }
    catch {
        return readWithFileReaderArrayBuffer(file);
    }
}
function extractBase64FromDataUrl(dataUrl: string): string {
    const commaIndex = dataUrl.indexOf(',');
    if (commaIndex < 0 || commaIndex === dataUrl.length - 1) {
        throw new Error('Invalid data URL');
    }
    return dataUrl.slice(commaIndex + 1);
}
/**
 * Converts a file to base64 string (without data URL prefix).
 * Prefers FileReader data URLs, then falls back to buffer-based encoding.
 */
export async function convertToBase64(file: File): Promise<string> {
    try {
        const dataUrl = await readWithFileReaderDataUrl(file);
        return extractBase64FromDataUrl(dataUrl);
    }
    catch {
        try {
            const buffer = await readFileBuffer(file);
            return encodeArrayBuffer(buffer);
        }
        catch (err) {
            const details = err instanceof Error ? ` (${err.message})` : '';
            throw new AttachmentError('read', `Failed to read file: ${file.name}${details}`, { name: file.name });
        }
    }
}
/**
 * Creates a data URL from base64 string and MIME type
 */
export function createDataUrl(base64: string, mimeType: string): string {
    return `data:${mimeType};base64,${base64}`;
}
/** Formats a file size in human-readable, locale-aware units. */
export function formatFileSize(bytes: number, locale?: string): string {
    return formatBytes(bytes, locale);
}
/**
 * Validates multiple files don't exceed count limit
 * @throws Error if count exceeds limit
 */
export function validateFileCount(currentCount: number, newCount: number, maxCount: number = 10): void {
    const total = currentCount + newCount;
    if (total > maxCount) {
        throw new AttachmentError('count', `Cannot attach more than ${maxCount} files (attempting to add ${total})`, { max: maxCount });
    }
}
// ─── Shared file visual metadata ──────────────────────────────────────────────
import { File, FileCode, FileCsv, FileDoc, FilePdf, FileText, FileXls, Image as ImageIcon, ChartBar, Table as TableIcon, } from '../icons';
export interface FileVisual {
    /** Phosphor icon component */
    icon: typeof File;
    /** Class for the icon colour. Office types wear the colour people know them by; the icon still names the type. */
    iconColor: string;
    /** Class for the icon container background */
    bgColor: string;
    /** Short label (PDF, CSV, XLS, etc.) */
    label: string;
}
/**
 * Resolves visual metadata (icon, colors, label) for a file based on
 * its MIME type and/or filename. Single source of truth used by
 * AttachmentGrid, SessionArtifactList, DownloadCard, etc.
 */
export function getFileVisual(mimeType?: string, filename?: string): FileVisual {
    const mime = (mimeType || '').toLowerCase();
    const name = (filename || '').toLowerCase();
    // Images
    if (mime.startsWith('image/') || /\.(png|jpe?g|gif|webp|svg|bmp)$/.test(name)) {
        return {
            icon: ImageIcon,
            iconColor: 'bichat-tone-violet',
            bgColor: 'bichat-tint',
            label: 'IMG',
        };
    }
    // PDF
    if (mime.includes('pdf') || name.endsWith('.pdf')) {
        return {
            icon: FilePdf,
            iconColor: 'bichat-tone-red',
            bgColor: 'bichat-tint',
            label: 'PDF',
        };
    }
    // Excel / spreadsheet
    if (mime === 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' ||
        mime.includes('excel') ||
        mime.includes('spreadsheet') ||
        /\.xlsx?$/.test(name)) {
        return {
            icon: FileXls,
            iconColor: 'bichat-tone-green',
            bgColor: 'bichat-tint',
            label: 'XLS',
        };
    }
    // CSV / TSV
    if (mime.includes('csv') || mime.includes('tab-separated') || /\.(csv|tsv)$/.test(name)) {
        return {
            icon: FileCsv,
            iconColor: 'bichat-tone-green',
            bgColor: 'bichat-tint',
            label: 'CSV',
        };
    }
    // Word documents
    if (mime.includes('wordprocessingml') || mime.includes('msword') || /\.docx?$/.test(name)) {
        return {
            icon: FileDoc,
            iconColor: 'bichat-tone-blue',
            bgColor: 'bichat-tint',
            label: 'DOC',
        };
    }
    // Code / structured data (JSON, XML, YAML, etc.)
    if (mime.includes('json') || mime.includes('xml') || mime.includes('yaml') ||
        mime.includes('javascript') || mime.includes('typescript') ||
        /\.(json|xml|ya?ml|js|ts)$/.test(name)) {
        const l = mime.includes('json') || name.endsWith('.json') ? 'JSON'
            : mime.includes('xml') || name.endsWith('.xml') ? 'XML'
                : mime.includes('yaml') || /\.ya?ml$/.test(name) ? 'YAML'
                    : 'CODE';
        return {
            icon: FileCode,
            iconColor: 'bichat-text-2',
            bgColor: 'bichat-fill',
            label: l,
        };
    }
    // Plain text / markdown / log
    if (mime.startsWith('text/') || /\.(txt|md|log)$/.test(name)) {
        return {
            icon: FileText,
            iconColor: 'bichat-text-2',
            bgColor: 'bichat-fill',
            label: 'TEXT',
        };
    }
    // Fallback
    return {
        icon: File,
        iconColor: 'bichat-text-2',
        bgColor: 'bichat-fill',
        label: (mime.split('/')[1] || 'FILE').toUpperCase().slice(0, 4),
    };
}
/** Chart-specific visual (not mime-based, used for artifact type = 'chart') */
export const CHART_VISUAL: FileVisual = {
    icon: ChartBar,
    iconColor: 'bichat-tone-violet',
    bgColor: 'bichat-tint',
    label: 'CHART',
};
/** Visual of a table artifact */
export const TABLE_VISUAL: FileVisual = {
    icon: TableIcon,
    iconColor: 'bichat-tone-teal',
    bgColor: 'bichat-tint',
    label: 'TABLE',
};
