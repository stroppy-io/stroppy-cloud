import { createDataFrame, FieldType } from '@grafana/data'
import { test } from 'vitest'
import { stateLanes } from './state-timeline'

const ticks = Array.from({ length: 10_000 }, (_, i) => i * 1000)
const input = [
  createDataFrame({
    fields: [
      { name: 'time', type: FieldType.time, values: ticks },
      { name: 'ready', type: FieldType.boolean, values: ticks.map((_, i) => i % 128 < 100) },
    ],
  }),
]

test('prepare a state lane from 10k samples', async ({ bench }) => {
  const prepare = stateLanes
  await bench('sort, clip and coalesce', () => {
    prepare(input, 0, 10_000_000)
  }).run()
})
