import { expect, it } from 'vitest'
import { matrixSubmissionCounts } from './matrix-submission'

it.each([
  ['empty submission', [], { launched: 0, refused: 0 }],
  ['recorded run', [{ run_id: 'run' }], { launched: 1, refused: 0 }],
  ['refusal', [{ refusal: 'limit' }], { launched: 0, refused: 1 }],
  ['not yet submitted', [{}], { launched: 0, refused: 0 }],
  ['refusal with an old id', [{ run_id: 'run', refusal: 'limit' }], { launched: 0, refused: 1 }],
] as const)('counts %s without inventing a run status', (_, cells, counts) => {
  expect(matrixSubmissionCounts(cells)).toEqual(counts)
})
