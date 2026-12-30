/** Translation hook using the locale from IotaContext. */
import { useIotaContext } from '../context/IotaContext';
export type TranslateParams = Record<string, string | number | boolean>;
/** Looks up `key` and fills its `{{param}}` placeholders. Returns the key when there is no text for it. */
export function translateKey(translations: Record<string, string>, key: string, params?: TranslateParams): string {
    const raw = translations[key];
    if (typeof raw !== 'string' || !raw.trim())
        return key;
    return params ? raw.replace(/{{(\w+)}}/g, (match, name: string) => name in params ? String(params[name]) : match) : raw;
}
export function useTranslation() {
    const { translations, language } = useIotaContext().locale;
    return {
        t: (key: string, params?: TranslateParams): string => translateKey(translations, key, params),
        locale: language,
    };
}
