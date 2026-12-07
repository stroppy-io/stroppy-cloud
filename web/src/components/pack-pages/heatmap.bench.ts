import { createDataFrame, FieldType } from '@grafana/data'
import { test } from 'vitest'
import { heatCellAt, heatmaps } from './heatmap'

const rows = Array.from({ length: 10_000 }, (_, i) => ({
  time: Math.floor(i / 100) * 1000,
  bucket: i % 100,
}))
const data = [
  createDataFrame({
    fields: [
      { name: 'xMin', type: FieldType.time, values: rows.map((r) => r.time) },
      { name: 'xMax', type: FieldType.time, values: rows.map((r) => r.time + 1000) },
      { name: 'yMin', type: FieldType.number, values: rows.map((r) => r.bucket) },
      { name: 'yMax', type: FieldType.number, values: rows.map((r) => r.bucket + 1) },
      { name: 'count', type: FieldType.number, values: rows.map((r) => r.bucket % 10) },
    ],
  }),
]

test('10k heatmap cells', async ({ bench }) => {
  const prepare = heatmaps,
    find = heatCellAt
  const panel = prepare(data, 0, 100_000)?.[0]
  if (!panel) throw new Error('invalid benchmark frame')
  await bench('prepare visible cells', () => {
    prepare(data, 0, 100_000)
  }).run()
  await bench('hit test', () => {
    find(panel, 50_400, 54.5)
  }).run()
})
