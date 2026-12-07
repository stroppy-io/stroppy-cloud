import type { Schemas } from '@api/types'

// CompareRequest.deadband_pct in the OpenAPI contract.
export const DEFAULT_COMPARISON_DEADBAND = 1

export function comparisonRequest(
  runIds: string[],
  baseline?: string,
  deadband = DEFAULT_COMPARISON_DEADBAND
): Schemas['CompareRequest'] {
  return {
    run_ids: runIds,
    baseline_run_id: baseline && runIds.includes(baseline) ? baseline : runIds[0],
    deadband_pct: deadband,
  }
}

// The difference in percent with the sign and one decimal: +5.7%, -13.5%.
export function formatComparisonDelta(value: number): string {
  const rounded = Math.round(value * 10) / 10

  return `${rounded > 0 ? '+' : ''}${Number(rounded.toPrecision(12))}%`
}
