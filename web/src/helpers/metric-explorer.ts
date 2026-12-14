// The metric explorer's pure parts: what a picked chart is in the URL, the unit a name implies,
// how a series is named and how lists sort.

import type { components } from '@api/schema'

type MetricName = components['schemas']['RunMetricNames']['data'][number]
type SeriesItem = components['schemas']['RunMetricSeries']['series'][number]
export type ExplorerFn = components['schemas']['MetricSeriesFn']
export type ExplorerAgg = components['schemas']['MetricSeriesAgg']
/** A metric the run's test declared for its Metrics tab. */
export type DeclaredPick = components['schemas']['RunMetricPick']

/** One chart of the explorer: a stored name and how it is drawn, or an expression. */
export interface Pick {
  /** The key of the test's pick this chart still is as declared. */
  key?: string
  /** A MetricsQL expression of the run in place of a name; it aggregates by itself. */
  expr?: string
  /** The panel's title: the word of a declared pick. */
  title?: string
  name: string
  fn?: ExplorerFn
  by: string[]
  agg?: ExplorerAgg
}

// `~` never appears in a Prometheus or OTLP name, and survives the URL as is.
const SEP = '~'
const KEY = 'key:'

/** The link's "nothing is picked": without it the tab opens on the test's picks again. */
export const NO_PICKS = '-'

/** A declared pick as the explorer draws it: an expression is named by its key. */
export function declaredPick(p: DeclaredPick): Pick {
  const { name, expr, fn, by, agg } = p.source
  return {
    key: p.key,
    title: p.title || undefined,
    name: name || p.key,
    expr: expr || undefined,
    fn: fn || undefined,
    by: by ?? [],
    agg: agg || undefined,
  }
}

/** A declared pick keeps its key in the link; one changed on the tab is written in full. */
export function encodePick(p: Pick, declared: readonly DeclaredPick[] = []): string {
  const own = declared.filter((d) => d.key === p.key).map(declaredPick)[0]
  if (own && samePick(own, p)) return KEY + p.key
  const title = p.title ? encodeURIComponent(p.title) : ''
  return [p.name, p.fn ?? '', p.by.join(','), p.agg ?? '', title].join(SEP)
}

export function decodePick(s: string, declared: readonly DeclaredPick[] = []): Pick | undefined {
  if (s === NO_PICKS) return undefined
  if (s.startsWith(KEY)) {
    const key = s.slice(KEY.length)
    return declared.filter((d) => d.key === key).map(declaredPick)[0]
  }
  const [name, fn, by, agg, title] = s.split(SEP)
  if (!name) return undefined
  return {
    name,
    fn: fn === 'value' || fn === 'rate' ? fn : undefined,
    by: by ? by.split(',').filter(Boolean) : [],
    agg: agg === 'sum' || agg === 'avg' || agg === 'max' || agg === 'min' ? agg : undefined,
    title: title ? wordOf(title) : undefined,
  }
}

/** The charts drawn: those the link names, else the test's own picks in their order. */
export function picksOf(
  named: readonly string[] | undefined,
  declared: readonly DeclaredPick[]
): Pick[] {
  if (named) return named.map((s) => decodePick(s, declared)).filter((p): p is Pick => !!p)
  return declared.map(declaredPick)
}

function samePick(a: Pick, b: Pick): boolean {
  return (
    a.name === b.name &&
    a.expr === b.expr &&
    a.fn === b.fn &&
    a.agg === b.agg &&
    a.title === b.title &&
    a.by.join(',') === b.by.join(',')
  )
}

function wordOf(encoded: string): string | undefined {
  try {
    return decodeURIComponent(encoded)
  } catch {
    return undefined
  }
}

/**
 * The display unit a name implies (Prometheus naming: base units in the suffix). A rate of a
 * byte counter is bytes per second; a rate of a seconds counter is a share of one second.
 */
export function unitOf(name: string, fn: ExplorerFn): string | undefined {
  const base = name.replace(/(_total|\.total)$/, '')
  if (/_bytes$|\.bytes$|_bytes_/.test(base)) return fn === 'rate' ? 'Bps' : 'bytes'
  if (/_seconds$|\.seconds$/.test(base)) return fn === 'rate' ? 'percentunit' : 's'
  if (/_ratio$/.test(base)) return 'percentunit'
  if (/percent$/.test(base)) return 'percent'
  if (/_ms$|_milliseconds$/.test(base)) return 'ms'
  return fn === 'rate' ? 'ops' : undefined
}

/** A series' legend: its own labels, then where it comes from. */
export function seriesLabel(s: SeriesItem, metric: string): string {
  const own = Object.entries(s.labels)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`)
  const where = [s.machine, s.container && s.container !== s.machine ? s.container : undefined]
    .filter(Boolean)
    .join(' · ')
  const parts = [...own, where].filter(Boolean)
  return parts.length ? parts.join(', ') : metric
}

export type NameSort = 'name' | '-name' | 'series' | '-series' | 'origin'

export function sortNames(list: MetricName[], sort: NameSort): MetricName[] {
  const out = [...list]
  const byName = (a: MetricName, b: MetricName) => a.name.localeCompare(b.name)
  switch (sort) {
    case '-name':
      return out.sort((a, b) => byName(b, a))
    case 'series':
      return out.sort((a, b) => b.series - a.series || byName(a, b))
    case '-series':
      return out.sort((a, b) => a.series - b.series || byName(a, b))
    case 'origin':
      return out.sort((a, b) => a.origin.localeCompare(b.origin) || byName(a, b))
    default:
      return out.sort(byName)
  }
}

export interface NameFilter {
  q?: string
  origin?: string[]
  kind?: string[]
  role?: string[]
  machine?: string[]
  container?: string[]
}

const anyIn = (have: string[], want?: string[]) =>
  !want?.length || have.some((v) => want.includes(v))

/** Search matches the name and its containers; every other filter is an any-of. */
export function filterNames(list: MetricName[], f: NameFilter): MetricName[] {
  const q = f.q?.trim().toLowerCase()
  return list.filter(
    (m) =>
      (!q ||
        m.name.toLowerCase().includes(q) ||
        m.containers.some((c) => c.toLowerCase().includes(q))) &&
      (!f.origin?.length || f.origin.includes(m.origin)) &&
      (!f.kind?.length || f.kind.includes(m.kind)) &&
      anyIn(m.roles, f.role) &&
      anyIn(m.machines, f.machine) &&
      anyIn(m.containers, f.container)
  )
}

/** Facet values with how many names have them, most frequent first. */
export function facetOf(list: MetricName[], pick: (m: MetricName) => string[]) {
  const counts = new Map<string, number>()
  for (const m of list) for (const v of pick(m)) counts.set(v, (counts.get(v) ?? 0) + 1)
  return [...counts.entries()]
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([value, count]) => ({ value, count }))
}

export type SeriesSortKey =
  | 'label'
  | 'machine'
  | 'container'
  | 'avg'
  | 'min'
  | 'max'
  | 'last'
  | 'p95'

export function sortSeries<T extends SeriesItem & { label: string }>(
  list: T[],
  key: SeriesSortKey,
  desc: boolean
): T[] {
  const value = (s: T): string | number => {
    switch (key) {
      case 'label':
        return s.label
      case 'machine':
        return s.machine ?? ''
      case 'container':
        return s.container ?? ''
      default:
        return s.aggregates?.[key] ?? Number.NEGATIVE_INFINITY
    }
  }
  return [...list].sort((a, b) => {
    const x = value(a)
    const y = value(b)
    const c =
      typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y))
    return desc ? -c : c
  })
}
