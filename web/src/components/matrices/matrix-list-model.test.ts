import type { MatrixWrite } from '@api/queries/presets'
import { describe, expect, it } from 'vitest'
import { filterMatrices } from './matrix-list-model'
import { axisSummary } from './matrix-model'

describe('the search of the matrices list', () => {
  const matrices: MatrixWrite[] = [
    {
      name: 'sizes',
      description: 'Three sizes',
      presets: ['p1'],
      axes: [{ input: 'warehouses', values: [10, 20] }],
    },
    { name: 'quick', presets: ['p1'], axes: [] },
  ]

  it.each([
    ['everything', undefined, 2],
    ['nothing narrowed', '  ', 2],
    ['a name', 'SIZE', 1],
    ['a description', 'three', 1],
    ['an axis', 'warehouses', 1],
    ['what is not there', 'mysql', 0],
  ])('keeps %s', (_name, q, count) => {
    expect(filterMatrices(matrices, q, axisSummary)).toHaveLength(count)
  })
})
