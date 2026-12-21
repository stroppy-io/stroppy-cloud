import { i18n } from '@lib/i18n'

export function relativeTime(iso: string | null | undefined, now = Date.now()): string {
  if (!iso) return '—'
  const diff = (now - new Date(iso).getTime()) / 1000
  const abs = Math.abs(diff)
  const rtf = new Intl.RelativeTimeFormat(i18n.language, { numeric: 'auto' })
  const sign = diff >= 0 ? -1 : 1
  if (abs < 45) return rtf.format(sign * Math.round(abs), 'second')
  if (abs < 3600) return rtf.format(sign * Math.round(abs / 60), 'minute')
  if (abs < 86400) return rtf.format(sign * Math.round(abs / 3600), 'hour')
  // Past a day, days are calendar days: `numeric: 'auto'` says «tomorrow»,
  // which 34 hours ahead in the evening is not.
  if (abs < 86400 * 30) return rtf.format(calendarDays(now, new Date(iso).getTime()), 'day')
  return new Date(iso).toLocaleDateString(i18n.language)
}

// Local calendar days from one instant to another; rounding absorbs a DST hour.
export function calendarDays(from: number, to: number): number {
  const midnight = (t: number) => new Date(t).setHours(0, 0, 0, 0)
  return Math.round((midnight(to) - midnight(from)) / 86_400_000)
}

export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  return new Date(iso).toLocaleString(i18n.language, { dateStyle: 'medium', timeStyle: 'short' })
}

export function formatTime(iso: string | null | undefined): string {
  if (!iso) return '—'
  return new Date(iso).toLocaleTimeString(i18n.language, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  })
}

// formatClock is the hour and minute in the UI language: "15:33" or "3:33 PM",
// never a 12-hour clock without its half of the day.
export function formatClock(iso: string | null | undefined): string {
  if (!iso) return '—'
  return new Date(iso).toLocaleTimeString(i18n.language, { hour: '2-digit', minute: '2-digit' })
}

export function formatDate(iso: string | null | undefined): string {
  if (!iso) return '—'
  return new Date(iso).toLocaleDateString(i18n.language, { dateStyle: 'medium' })
}

// ECMAScript TimeClip: a Date represents at most 100 million days from the epoch.
export function isEpochMillis(value: number): boolean {
  return Number.isSafeInteger(value) && Math.abs(value) <= 8_640_000_000_000_000
}

export function instantFormatter(language: string) {
  return new Intl.DateTimeFormat(language, {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    fractionalSecondDigits: 3,
  })
}
