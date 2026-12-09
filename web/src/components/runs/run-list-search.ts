import { triggerValues } from '@api/enums'
import type { RunListQuery } from '@api/queries/runs'
import {
  authorParam,
  csvSchema,
  joinSearch,
  orderSchema,
  refreshSchema,
  secondsToDuration,
  sizeSchema,
} from '@components/DataTable/list-search'
import { z } from 'zod'

export const RUN_SORT_KEYS = [
  'default',
  'qps',
  'p50',
  'errors',
  'started_at',
  'finished_at',
  'duration',
  'tps',
  'p99',
  'status',
  'name',
  'db_kind',
  'workload',
  'topology',
  'provider',
  'trigger',
  'author',
  'created_at',
  'updated_at',
] as const

// `measure:<key>` sorts a package run by its recorded value of that measure;
// the key is as the server names one.
const measureSort = /^measure:[a-z][a-z0-9_]*$/

type MeasureSort = `measure:${string}`

const isMeasureSort = (sort: string): sort is MeasureSort => sort.startsWith('measure:')

const runSortSchema = z
  .union([
    z.enum(RUN_SORT_KEYS),
    z.custom<MeasureSort>((sort) => typeof sort === 'string' && measureSort.test(sort)),
  ])
  .catch('default')

// Search params of /t/$slug/runs — the URL is the only source of truth for filters.
export const runListSearchSchema = z.object({
  q: z.string().optional().catch(undefined),
  name: z.string().optional().catch(undefined),
  status: z
    .array(z.enum(['pending', 'running', 'cancelling', 'completed', 'failed', 'cancelled']))
    .optional()
    .catch(undefined),
  kind: csvSchema,
  provider: csvSchema,
  trigger: z.array(z.enum(triggerValues)).optional().catch(undefined),
  author: csvSchema,
  labels: z.string().optional().catch(undefined),
  test: z.string().optional().catch(undefined),
  suiteRun: z.string().optional().catch(undefined),
  // A preset's runs, or the cells one matrix submission launched.
  preset: z.string().uuid().optional().catch(undefined),
  matrixRun: z.string().uuid().optional().catch(undefined),
  favorites: z.boolean().optional().catch(undefined),
  kept: z.boolean().optional().catch(undefined),
  startedFrom: z.string().optional().catch(undefined),
  startedTo: z.string().optional().catch(undefined),
  finishedFrom: z.string().optional().catch(undefined),
  finishedTo: z.string().optional().catch(undefined),
  durMin: z.coerce.number().optional().catch(undefined),
  durMax: z.coerce.number().optional().catch(undefined),
  sort: runSortSchema.default('default'),
  order: orderSchema.default('desc').catch('desc'),
  size: sizeSchema,
  refresh: refreshSchema('5s'),
})
export type RunListSearch = z.infer<typeof runListSearchSchema>
export const RUN_LIST_DEFAULTS = {
  sort: 'default',
  order: 'desc',
  size: 50,
  refresh: '5s',
} as const

export function toRunListQuery(s: RunListSearch): RunListQuery {
  return {
    search: joinSearch(s.q, s.name),
    status: s.status,
    kind: s.kind as RunListQuery['kind'],
    provider_profile: s.provider,
    trigger: s.trigger,
    author: authorParam(s.author),
    labels: s.labels,
    test_id: s.test,
    suite_run_id: s.suiteRun,
    preset_id: s.preset,
    matrix_run_id: s.matrixRun,
    favorites: s.favorites,
    stand_kept: s.kept,
    started_after: s.startedFrom,
    started_before: s.startedTo,
    finished_after: s.finishedFrom,
    finished_before: s.finishedTo,
    duration_min: secondsToDuration(s.durMin),
    duration_max: secondsToDuration(s.durMax),
    sort: isMeasureSort(s.sort) ? 'measure' : s.sort,
    measure: isMeasureSort(s.sort) ? s.sort.slice('measure:'.length) : undefined,
    order: s.order,
    limit: s.size,
  }
}
