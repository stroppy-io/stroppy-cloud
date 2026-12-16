import type { Comparison } from '@api/types'
import { z } from 'zod'

export const compareSearchSchema = z.object({
  // A comma-separated list, as the address bar carries it.
  runs: z
    .preprocess(
      (value) => (typeof value === 'string' ? value.split(',').filter(Boolean) : value),
      z.array(z.string())
    )
    .default([])
    .catch([]),
  changes: z.literal(true).optional().catch(undefined),
  baseline: z.string().optional().catch(undefined),
  deadband: z.number().min(0).max(50).optional().catch(undefined),
})
export type CompareSearch = z.infer<typeof compareSearchSchema>

export function changedMetric(
  cells: readonly Pick<Comparison['metrics'][number]['cells'][number], 'present' | 'verdict'>[]
) {
  return cells.some(
    (cell) => !cell.present || cell.verdict === 'worse' || cell.verdict === 'better'
  )
}
