import { differenceInCalendarDays, differenceInDays, differenceInHours, differenceInMinutes } from 'date-fns';
import { formatDate } from './format';
type Translate = (key: string, params?: Record<string, string | number>) => string;
/**
 * Short relative time ("5m ago", "2h ago"); a full date once it is older than a week.
 * Keys: BiChat.RelativeTime.{JustNow,MinutesAgo,HoursAgo,DaysAgo}. English is used without `t`.
 */
export function formatRelativeTime(date: string | Date, t?: Translate, locale?: string): string {
    const messageDate = new Date(date);
    if (Number.isNaN(messageDate.getTime())) {
        return '';
    }
    const now = new Date();
    const minutes = differenceInMinutes(now, messageDate);
    const hours = differenceInHours(now, messageDate);
    const days = differenceInDays(now, messageDate);
    if (minutes < 1) {
        return t ? t('BiChat.RelativeTime.JustNow') : 'Just now';
    }
    if (minutes < 60) {
        return t ? t('BiChat.RelativeTime.MinutesAgo', { count: minutes }) : `${minutes}m ago`;
    }
    if (hours < 24) {
        return t ? t('BiChat.RelativeTime.HoursAgo', { count: hours }) : `${hours}h ago`;
    }
    if (days <= 7) {
        return t ? t('BiChat.RelativeTime.DaysAgo', { count: days }) : `${days}d ago`;
    }
    return formatDate(messageDate, locale ?? (t ? 'ru' : 'en'));
}
/** "Today", "Yesterday" or a date for a calendar day in the viewer's zone. */
export function formatDayLabel(date: Date, t: Translate, locale?: string): string {
    const days = differenceInCalendarDays(new Date(), date);
    if (days === 0) {
        return t('BiChat.DateGroup.Today');
    }
    return days === 1 ? t('BiChat.DateGroup.Yesterday') : formatDate(date, locale);
}
