import type { Schemas } from '@api/types'
import { createDataFrame, createTheme, FieldType } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import report from '../../../../packs/acme/s3-compat@v0/testdata/report.json'
import { codeContent, keyValues } from './content'
import { sourceKey } from './sources'

const file: Schemas['PackSource'] = { kind: 'file', file: 'report', path: '$.summary' }
const rate: Schemas['PackSource'] = { kind: 'measure_value', measure: 'throughput' }
const theme = createTheme()

describe('code content', () => {
  it.each([
    '',
    'a\n  b\n',
    '<strong>literal</strong>',
  ])('returns literal code unchanged: %j', (content) => {
    expect(codeContent({ kind: 'code', params: { content } }, [])).toBe(content)
  })
  it('prints a JSON file value without frame metadata', () => {
    const f = createDataFrame({
      fields: [{ name: 'summary', type: FieldType.other, values: [report.summary] }],
    })
    expect(codeContent({ kind: 'code', sources: [file] }, [f])).toBe(
      JSON.stringify(report.summary, null, 2)
    )
  })
  it('keeps labels when a source has a single tagged field', () => {
    const frame = createDataFrame({
      fields: [{ name: 'value', type: FieldType.number, labels: { node: 'replica' }, values: [3] }],
    })
    const content = JSON.parse(codeContent({ kind: 'code' }, [frame]) ?? '')
    expect(content[0].fields[0]).toEqual({
      name: 'value',
      labels: { node: 'replica' },
      values: [3],
    })
  })
  it('does not drop rows or labels from a multi-series result', () => {
    const data = createDataFrame({
      fields: ['read', 'write'].map((io) => ({
        name: 'value',
        labels: { io },
        type: FieldType.number,
        values: [1, 2],
      })),
    })
    const text = codeContent({ kind: 'code' }, [data])
    expect(JSON.parse(text ?? '')).toEqual([
      {
        fields: ['read', 'write'].map((io) => ({ name: 'value', labels: { io }, values: [1, 2] })),
      },
    ])
  })
  it('distinguishes a missing answer from a JSON null or an empty string', () => {
    expect(codeContent({ kind: 'code' }, [])).toBeUndefined()
    for (const [value, text] of [
      [null, 'null'],
      ['', ''],
    ] as const) {
      const f = createDataFrame({ fields: [{ name: 'v', type: FieldType.other, values: [value] }] })
      expect(codeContent({ kind: 'code' }, [f])).toBe(text)
    }
  })
})

describe('key/value entries', () => {
  it('keeps declaration order, current labelled values and missing entries', () => {
    const f = createDataFrame({
      fields: [
        { name: 'time', type: FieldType.time, values: [1000, 2000] },
        ...['read', 'write'].map((io, i) => ({
          name: 'Value',
          type: FieldType.number,
          config: { unit: 'reqps' },
          labels: { io },
          values: [9, i ? null : 0],
        })),
      ],
    })
    const pair = (key: string, source: Schemas['PackSource']) => ({
      key,
      widget: { kind: 'source', sources: [source] },
    })
    expect(
      keyValues(
        { kind: 'kv', tabs: [pair('rate', rate), pair('report', file)] },
        new Map([[sourceKey(rate), [f]]]),
        new Map([['rate', 'Пропускная способность']]),
        theme
      )
    ).toEqual([
      { label: 'Пропускная способность · read', value: '0 req/s' },
      { label: 'Пропускная способность · write', value: '—' },
      { label: 'report', value: '—' },
    ])
  })
  it('keeps false as data', () => {
    const f = createDataFrame({
      fields: [{ name: 'enabled', type: FieldType.boolean, values: [false] }],
    })
    expect(
      keyValues(
        { kind: 'kv', tabs: [{ key: 'enabled', widget: { kind: 'source', sources: [file] } }] },
        new Map([[sourceKey(file), [f]]]),
        new Map(),
        theme
      )
    ).toEqual([{ label: 'enabled', value: 'false' }])
  })
})
