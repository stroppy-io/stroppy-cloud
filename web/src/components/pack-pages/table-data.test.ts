import { createDataFrame, createTheme, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import report from '../../../../packs/acme/s3-compat@v0/testdata/report.json'
import { tableData } from './table-data'

const theme = createTheme()
const rows = report.tests.filter((row) => row.outcome !== 'passed')
const frame = createDataFrame({
  fields: [
    { name: 'outcome', type: FieldType.string, values: rows.map((row) => row.outcome) },
    { name: 'count', type: FieldType.number, values: [10, 2] },
    { name: 'nodeid', type: FieldType.string, values: rows.map((row) => row.nodeid) },
  ],
})

describe('pack table', () => {
  it('projects the S3 report columns in declaration order', () => {
    const data = tableData(frame, { columns: ['nodeid', 'outcome'] }, theme)
    expect(data.fields.map((f) => f.name)).toEqual(['nodeid', 'outcome'])
    expect(data.fields[0].values).toEqual(rows.map((row) => row.nodeid))
  })
  it('sorts numerically by a hidden source field without changing another widget’s rows', () => {
    const data = tableData(frame, { columns: ['outcome'], sort: 'count' }, theme)
    expect(data.fields[0].values).toEqual(['skipped', 'failed'])
    expect(frame.fields[0].values).toEqual(['failed', 'skipped'])
  })
  it('shows an absent requested field as missing, never an unrelated column', () => {
    const data = tableData(frame, { columns: ['absent', 'absent'] }, theme)
    expect(data.fields.map((f) => f.name)).toEqual(['absent'])
    expect(data.fields[0].values).toEqual([null, null])
  })
  it.each([
    undefined,
    {},
    { columns: [] },
    { sort: 'absent' },
  ])('preserves all source fields without a projection: %j', (params) => {
    expect(tableData(frame, params, theme).fields.map((f) => f.values)).toEqual(
      frame.fields.map((f) => f.values)
    )
  })
  it('supplies a display processor for raw and absent fields without modifying the source', () => {
    const data = tableData(frame, { columns: ['absent', 'outcome'] }, theme)
    expect(data.fields[0].display?.(null).text).toBe('—')
    expect(data.fields[1].display?.('failed').text).toBe('failed')
    expect(frame.fields[0].display).toBeUndefined()
  })
  it('keeps all labelled series of a requested field, without duplicating the column selection', () => {
    const wide = createDataFrame({
      fields: ['read', 'write'].map((io) => ({
        name: 'rate',
        type: FieldType.number,
        labels: { io },
        values: [4],
      })),
    })
    const data = tableData(wide, { columns: ['rate', 'rate'] }, theme)
    expect(data.fields.map((f) => f.labels?.io)).toEqual(['read', 'write'])
    expect(data.fields.map((f) => f.state?.displayName)).toEqual(['rate read', 'rate write'])
    expect(wide.fields[0].state?.displayName).toBeUndefined()
  })
  it('shows a gap in a raw numeric series as missing and keeps zero', () => {
    const raw = createDataFrame({
      fields: [{ name: 'rate', type: FieldType.number, values: [null, 0] }],
    })
    const field = tableData(raw, undefined, theme).fields[0]
    expect(field.display?.(null).text).toBe('—')
    expect(field.display?.(0).text).toBe('0')
    expect(raw.fields[0].config.noValue).toBeUndefined()
  })
  it('preserves headers of a zero-row response', () => {
    const empty = createDataFrame({
      fields: [{ name: 'outcome', type: FieldType.string, values: [] }],
    })
    const data = tableData(empty, { columns: ['nodeid', 'outcome'] }, theme)
    expect(data.length).toBe(0)
    expect(data.fields.map((f) => f.name)).toEqual(['nodeid', 'outcome'])
  })
})
