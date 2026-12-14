import { pageTabsSearch } from '@components/pack-pages/layout'
import { z } from 'zod'

export type MetricsView = 'key' | 'all'

// The view of the metrics tab and the page tabs the test's page may hold, both in the link.
export const metricsViewSearch = z.object({
  view: z.enum(['key', 'all']).optional().catch(undefined),
  ...pageTabsSearch.shape,
})

/**
 * The view shown: the one the link names, else the test's own page when the
 * pinned package declares one, else the explorer of every metric.
 */
export function metricsViewOf(picked: MetricsView | undefined, hasPage: boolean): MetricsView {
  if (picked) return picked
  return hasPage ? 'key' : 'all'
}
