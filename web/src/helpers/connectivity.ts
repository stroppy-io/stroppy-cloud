import type { ConnectivityPair, RunConnectivity } from '@api/types'

export type ConnectivityTone = 'none' | 'ok' | 'warning' | 'error'

// The block's verdict: no paths is not a check, a failed required path is an error,
// and a failure of a noncritical path is a warning.
export function connectivityTone(
  c: Pick<RunConnectivity, 'total' | 'failed' | 'critical'>
): ConnectivityTone {
  if (c.total === 0) return 'none'
  if (c.critical > 0) return 'error'
  if (c.failed > 0) return 'warning'
  return 'ok'
}

// Rows to show: failed paths (critical first), all paths when asked.
export function connectivityRows(c: RunConnectivity, showAll: boolean): ConnectivityPair[] {
  const rank = (p: ConnectivityPair) => (p.outcome === 'ok' ? 2 : p.critical ? 0 : 1)
  const rows = [...c.pairs].sort((a, b) => rank(a) - rank(b))
  return showAll ? rows : rows.filter((p) => p.outcome !== 'ok')
}
