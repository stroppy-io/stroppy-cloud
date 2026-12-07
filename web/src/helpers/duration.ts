// A duration in the units people read: milliseconds under a second,
// seconds above, formatted by the locale (Intl unit formatting).

export function formatDuration(ms: number, locale: string): string {
  const underSecond = ms < 1000
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: underSecond ? 'millisecond' : 'second',
    unitDisplay: 'short',
    maximumFractionDigits: underSecond ? 0 : 1,
  }).format(underSecond ? Math.round(ms) : ms / 1000)
}
