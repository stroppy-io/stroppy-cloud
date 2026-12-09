import type { Schemas } from '@api/types'

type Cell = Pick<Schemas['PackMatrixCell'], 'run_id' | 'refusal'>

export function matrixSubmissionCounts(cells: readonly Cell[]) {
  let launched = 0
  let refused = 0
  for (const cell of cells) {
    if (cell.refusal) refused++
    else if (cell.run_id) launched++
  }
  return { launched, refused }
}
