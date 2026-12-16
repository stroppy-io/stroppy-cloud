import { telemetrySearchSchema } from '@components/runs/detail/telemetry-search'
import type { LogLineFilter } from '@helpers/log-lines'
import type { TelemetryRange } from '@hooks/useTelemetryRange'
import { z } from 'zod'

// Page sizes offered to the reader; the server caps `limit` at 200.
export const LOG_LIMITS = [50, 100, 200] as const
export const LOG_LIMIT_DEFAULT = LOG_LIMITS[2]

const arr = () => z.array(z.string()).optional().catch(undefined)
const str = () => z.string().optional().catch(undefined)
// URL = source of truth: every filter, the search phrase, the page size, the deep-linked line
// (`line` = server `seq`) plus wrapping, paused tail and the shared telemetry window (`from`/`to`/`refresh`).
export const runLogsSearchSchema = telemetrySearchSchema.extend({
  filters: z.literal(true).optional().catch(undefined),
  role: arr(),
  machine: arr(),
  container: arr(),
  stream: arr(),
  phase: arr(),
  level: arr(),
  q: str(),
  logsQL: str(),
  wrap: z.literal(true).optional().catch(undefined),
  tail: z.literal(false).optional().catch(undefined),
  // Line `seq` (< 2^53, exact as a JS number). Kept numeric so the URL stays `?line=<seq>`:
  // a digit-only string would be re-serialized by the router as `?line="<seq>"`.
  line: z.coerce.number().int().nonnegative().optional().catch(undefined),
  limit: z
    .union([z.literal(LOG_LIMITS[0]), z.literal(LOG_LIMITS[1]), z.literal(LOG_LIMITS[2])])
    .optional()
    .catch(undefined),
})
export type RunLogsSearch = z.infer<typeof runLogsSearchSchema>

export function logFilter(
  search: RunLogsSearch,
  window: Pick<TelemetryRange, 'isDefault' | 'start' | 'end'>
): LogLineFilter {
  return {
    role: search.role,
    machine: search.machine,
    container: search.container,
    stream: search.stream,
    phase: search.phase,
    level: search.level,
    q: search.q,
    start: window.isDefault ? undefined : window.start,
    end: window.isDefault ? undefined : window.end,
  }
}
