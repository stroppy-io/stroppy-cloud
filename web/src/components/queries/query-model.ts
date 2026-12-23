import type { PackQueryMeasure, PackQuerySpec } from '@api/queries/tenant-queries'
import { unitText } from '@helpers/format'
import { z } from 'zod'

// The facts of a run a query narrows and groups by, beside the labels the
// measure recorded (`label.<key>`) and the launch inputs that are no
// secrets (`input.<key>`).
export const PLATFORM_DIMENSIONS = [
  'test',
  'version',
  'class',
  'hardware',
  'origin',
  'provider',
  'region',
] as const

export const AGGREGATES = ['best', 'median', 'latest'] as const
export const WINDOWS = ['7d', '30d', '90d', '1y', 'all'] as const

const key = /^[a-z][a-z0-9_]*$/
const dimension = /^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)?$/

// A dimension is one of the platform's facts, or a label or an input by key.
export const dimensionSchema = z
  .string()
  .refine(
    (name) =>
      (PLATFORM_DIMENSIONS as readonly string[]).includes(name) ||
      (dimension.test(name) && /^(label|input)\./.test(name)),
    'not a dimension'
  )

// A filter entry in the address: `dimension:value,value`.
const filterEntry = z.string().refine((entry) => {
  const at = entry.indexOf(':')
  return at > 0 && dimensionSchema.safeParse(entry.slice(0, at)).success
})

// A list of at most `most` entries where one the address carries wrongly is
// dropped alone, not the rest with it. A hand-written address may give the
// list as one text, `a,b`.
function kept(entry: z.ZodType<string>, most: number, split = true) {
  return z.preprocess((list) => {
    const items =
      typeof list === 'string'
        ? split
          ? list.split(',')
          : [list]
        : Array.isArray(list)
          ? list
          : []
    return items.filter((item) => entry.safeParse(item).success).slice(0, most)
  }, z.array(entry))
}

// The spec of a query as the address carries it: a measure, its test, the
// aggregate, the window, the columns and the filters.
export const querySearchSchema = z.object({
  saved: z.literal(true).optional().catch(undefined),
  id: z.string().uuid().optional().catch(undefined),
  measure: z.string().regex(key).optional().catch(undefined),
  test: z.string().regex(key).optional().catch(undefined),
  aggregate: z.enum(AGGREGATES).default('best').catch('best'),
  window: z.enum(WINDOWS).default('30d').catch('30d'),
  // The first three of the columns the address carries; a fourth is dropped.
  rows: kept(dimensionSchema, 3).default([]).catch([]),
  // One filter per entry: `dimension:value,value`.
  filter: kept(filterEntry, 50, false)
    .transform((entries) => {
      const seen = new Set<string>()
      return entries.filter((entry) => {
        const key = dimensionOf(entry)
        if (seen.has(key)) return false
        seen.add(key)
        return true
      })
    })
    .default([])
    .catch([]),
})
export type QuerySearch = z.infer<typeof querySearchSchema>

export const QUERY_DEFAULTS = querySearchSchema.parse({})

// The change of a query as the address writes it: an empty list is no
// parameter.
export function addressOf(next: Partial<QuerySearch>): Partial<QuerySearch> {
  return {
    ...next,
    ...(next.rows?.length === 0 ? { rows: undefined } : {}),
    ...(next.filter?.length === 0 ? { filter: undefined } : {}),
  }
}

// A filter as the builder holds it.
export interface Filter {
  dimension: string
  values: string[]
}

// The spec the API takes; nothing while no measure is chosen.
export function specOf(search: QuerySearch): PackQuerySpec | undefined {
  if (!search.measure) return undefined
  const spec: PackQuerySpec = {
    measure: search.measure,
    aggregate: search.aggregate,
    window: search.window,
  }
  if (search.test) spec.test = search.test
  if (search.rows.length > 0) spec.rows = search.rows
  const where = whereOf(search.filter)
  if (Object.keys(where).length > 0) spec.where = where
  return spec
}

export function whereOf(filters: readonly string[]): Record<string, string[]> {
  const where: Record<string, string[]> = {}
  for (const { dimension, values } of filtersOf(filters)) {
    if (dimension && values.length > 0) where[dimension] = values
  }
  return where
}

// At most as many filters as columns: a query stays readable.
export const maxFilters = 3

// The filters of the address: a dimension and its values each.
export function filtersOf(filters: readonly string[]): Filter[] {
  return filters.map((entry) => {
    const at = entry.indexOf(':')
    return {
      dimension: entry.slice(0, at),
      values: entry
        .slice(at + 1)
        .split(',')
        .filter(Boolean)
        .map(readFilterValue),
    }
  })
}

export function filterOf(dimension: string, values: readonly string[]): string {
  return `${dimension}:${values.map(encodeURIComponent).join(',')}`
}

function readFilterValue(value: string): string {
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

function dimensionOf(entry: string): string {
  return entry.split(':', 1)[0]
}

// Keep unfilled rows in the address, not in the submitted query.
export function withFilter(
  search: QuerySearch,
  filter: Filter,
  previous = filter.dimension
): QuerySearch {
  const entry = filterOf(filter.dimension, filter.values)
  const index = search.filter.findIndex((value) => dimensionOf(value) === previous)
  return {
    ...search,
    filter:
      index < 0
        ? [...search.filter, entry]
        : search.filter.map((value, at) => (at === index ? entry : value)),
  }
}

export function withoutFilter(search: QuerySearch, dimension: string): QuerySearch {
  return { ...search, filter: search.filter.filter((entry) => dimensionOf(entry) !== dimension) }
}

// The search that shows a saved query.
export function searchOfSpec(id: string | undefined, spec: PackQuerySpec): QuerySearch {
  return {
    id,
    measure: spec.measure,
    test: spec.test,
    aggregate: spec.aggregate,
    window: spec.window,
    rows: spec.rows ?? [],
    filter: Object.entries(spec.where ?? {}).map(([name, values]) => filterOf(name, values)),
  }
}

// Whether the address still shows the saved query it names.
export function sameSpec(search: QuerySearch, spec: PackQuerySpec): boolean {
  const current = specOf(search)
  return (
    current !== undefined && JSON.stringify(canonical(current)) === JSON.stringify(canonical(spec))
  )
}

// A value as text with its keys sorted at every level.
function canonical(value: unknown): unknown {
  if (Array.isArray(value)) return value.map(canonical)
  if (value === null || typeof value !== 'object') return value
  const out: Record<string, unknown> = {}
  for (const key of Object.keys(value as Record<string, unknown>).sort()) {
    out[key] = canonical((value as Record<string, unknown>)[key])
  }
  return out
}

// The release whose words name a measure: the one behind its latest row.
export const releaseOf = (measure: Pick<PackQueryMeasure, 'test' | 'version'>) =>
  `${measure.test}@${measure.version}`

// The words of a release by its address (owner/name@version).
export type ReleaseWords = ReadonlyMap<string, ReadonlyMap<string, string>>

// The measures to choose from, the best known first: one entry per measure
// and test, the rows behind it as its count, named in the words of the
// release behind its latest row.
export function measureOptions(measures: readonly PackQueryMeasure[], releases: ReleaseWords) {
  return measures.map((measure) => {
    const dictionary = releases.get(releaseOf(measure))
    return {
      value: measureKey(measure),
      label: measureLabel(measure.measure, measure.test, dictionary),
      words: measureWords(measure.measure, measure.test, dictionary),
      description: unitText(measure.unit),
      measure,
    }
  })
}

// A measure and its test in the release's words; a key without a word reads
// as itself.
export function measureWords(
  measure: string,
  test: string,
  dictionary: ReadonlyMap<string, string> | undefined
) {
  return {
    measure: dictionary?.get(`measures.${measure}`) ?? measure,
    test: dictionary?.get('title') ?? test,
  }
}

// A measure and its test in one value, as the choice names them.
export function measureKey(measure: Pick<PackQueryMeasure, 'measure' | 'test'>): string {
  return `${measure.measure}@${measure.test}`
}

// The dimensions the builder offers for a measure: the platform's facts, the
// labels its rows carry and the launch inputs that are no secrets.
export function dimensionOptions(
  catalog: { inputs: readonly string[]; labels: readonly string[] } | undefined
): { value: string; group: 'platform' | 'label' | 'input' }[] {
  return [
    ...PLATFORM_DIMENSIONS.map((value) => ({ value, group: 'platform' as const })),
    ...(catalog?.labels ?? []).map((key) => ({ value: `label.${key}`, group: 'label' as const })),
    ...(catalog?.inputs ?? []).map((key) => ({ value: `input.${key}`, group: 'input' as const })),
  ]
}

export function measureLabel(
  measure: string,
  test: string | undefined,
  dictionary?: ReadonlyMap<string, string>
) {
  const words = measureWords(measure, test ?? '', dictionary)
  return test ? `${words.test} · ${words.measure}` : words.measure
}
