import { test } from 'vitest'
import { barValues, type ChartSeries } from './chart'

const categories = 10_000
const points: ChartSeries['points'] = Array.from({ length: categories }, (_, i) => [i, i])

test('align 10k category bars', async ({ bench }) => {
  const align = barValues
  await bench('align', () => {
    align(points, categories)
  }).run()
})
