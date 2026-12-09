import type { Schemas } from '@api/types'
import { describe, expect, it } from 'vitest'
import {
  noPackRows,
  packCell,
  packColumnMeasures,
  packMeasureTitle,
  packRowBatches,
  packRowCells,
  packRowColumns,
  packRowKeys,
  packRowsOf,
  packRowTitle,
  packRunColumnKeys,
  packTestKey,
  packTile,
} from './pack-rows'

type Widget = Schemas['PackWidget']

const stat = (measure?: string): Widget => ({
  kind: 'stat',
  sources: [{ kind: 'measure_value', measure }],
})
const cell = (column: string, ...children: Widget[]): Widget => ({
  kind: 'grid',
  params: { column },
  children,
})
const page = (...children: Widget[]): Schemas['PackRenderPage'] => ({
  texts: { 'columns.result': 'Result', 'measures.tps': 'Rate' },
  widget: { kind: 'row', children },
})

const postgresResult: Widget = {
  kind: 'grid',
  params: { column: 'result' },
  children: [{ kind: 'stat', sources: [{ kind: 'measure_value', measure: 'tpmc' }] }],
}
const postgres: Widget = {
  kind: 'row',
  children: [
    { kind: 'fmt', params: { column: 'subject' } },
    { kind: 'fmt', params: { column: 'workload' } },
    postgresResult,
  ],
}
const s3Result: Widget = {
  kind: 'grid',
  params: { column: 'result' },
  children: [{ kind: 'stat', sources: [{ kind: 'measure_value', measure: 'pass_rate' }] }],
}
const s3: Widget = {
  kind: 'row',
  children: [{ kind: 'fmt', params: { column: 'server' } }, s3Result],
}

describe('mixed package rows', () => {
  it('only shows the columns the selected run declares in its comparison header', () => {
    const rows = packRowsOf({
      pages: { postgres: { texts: {}, widget: postgres }, s3: { texts: {}, widget: s3 } },
      runs: { a: { test: 'postgres', locals: {} }, b: { test: 's3', locals: {} } },
    })
    expect(packRunColumnKeys(rows, 'b')).toEqual(['server', 'result'])
    expect(packRunColumnKeys(rows, 'a')).toEqual(['subject', 'workload', 'result'])
    expect(packRunColumnKeys(rows, 'missing')).toEqual([])
  })

  it('shares a column key without sharing its widget or data source', () => {
    const pgCells = packRowCells(postgres)
    const s3Cells = packRowCells(s3)
    expect(packRowColumns([pgCells, s3Cells, pgCells])).toEqual([
      'subject',
      'workload',
      'result',
      'server',
    ])
    expect(pgCells.get('result')).toBe(postgresResult)
    expect(s3Cells.get('result')).toBe(s3Result)
    expect(pgCells.has('server')).toBe(false)
    expect(s3Cells.has('subject')).toBe(false)
  })

  it('keeps a single declared widget without requiring a column dictionary', () => {
    const widget: Widget = {
      kind: 'sparkline',
      sources: [{ kind: 'measure_series', measure: 'tps' }],
    }
    expect([...packRowCells(widget)]).toEqual([['result', widget]])
  })

  it('places the effective default grid in the result column intact', () => {
    const grid: Widget = { kind: 'grid', children: [{ kind: 'stat' }, { kind: 'sparkline' }] }
    expect([...packRowCells(grid)]).toEqual([['result', grid]])
  })

  it.each([
    undefined,
    { kind: 'row' },
    { kind: 'grid', children: [] },
  ])('does not invent a column for an empty row: %j', (widget) => {
    expect(packRowColumns([packRowCells(widget)])).toEqual([])
  })
})

describe('dashboard tile declarations', () => {
  it('uses the entire tile with the tile render path, not a column from the row', () => {
    const widget: Widget = { kind: 'grid', children: [stat('latency'), stat('errors')] }
    expect(packTile({ widget, texts: {} })).toEqual({ widget, path: 'tile' })
    expect(packTile({ texts: {} })).toBeUndefined()
  })
})

describe('pack rows of the run table', () => {
  it.each([
    [0, []],
    [100, [100]],
    [101, [100, 1]],
    [200, [100, 100]],
  ] as const)('batches %i visible runs at the render endpoint limit', (count, sizes) => {
    const ids = Array.from({ length: count }, (_, i) => String(i))
    const batches = packRowBatches(ids)
    expect(batches.map((batch) => batch.length)).toEqual(sizes)
    expect(batches.flat()).toEqual(ids)
  })

  it('unions declared columns and run data across the decoded batches', () => {
    const first = { test: 'a/x', locals: {} }
    const later = { test: 'a/y', locals: {} }
    const rows = packRowsOf(
      { pages: { 'a/x': page(cell('result', stat())) }, runs: { first } },
      undefined,
      { pages: { 'a/y': page(cell('unshared', stat())) }, runs: { later } }
    )
    expect(packRowKeys(rows)).toEqual(['result', 'unshared'])
    expect([...rows.runs]).toEqual([
      ['first', first],
      ['later', later],
    ])
  })

  it('reads nothing from no set', () => {
    const rows = packRowsOf(undefined)
    expect(packRowKeys(rows)).toEqual([])
    expect(packRowKeys(noPackRows)).toEqual([])
  })

  it('unions the columns of the packages in the order of their pages', () => {
    const rows = packRowsOf({
      pages: {
        'a/x@v0/1/x': page(cell('subject', stat()), cell('result', stat('tps'))),
        'a/y@v0/1/y': page(cell('result', stat('qps')), cell('extra', stat())),
      },
      runs: {},
    })
    expect([...rows.pages.keys()]).toEqual(['a/x@v0/1/x', 'a/y@v0/1/y'])
    expect(packRowKeys(rows)).toEqual(['subject', 'result', 'extra'])
    // The title is the first package's text for the column, or the key.
    expect(packRowTitle(rows, 'result')).toBe('Result')
    expect(packRowTitle(rows, 'extra')).toBe('extra')
  })

  it('names a cell by its column and its path in the page', () => {
    const [first, second] = [cell('subject', stat()), cell('result', stat('tps'))]
    const rows = packRowsOf({ pages: { 'a/x@v0/1/x': page(first, second) }, runs: {} })
    const the = rows.pages.get('a/x@v0/1/x')
    expect(packCell(the, 'result')).toEqual({ widget: second, path: 'row/1' })
    expect(packCell(the, 'subject')).toEqual({ widget: first, path: 'row/0' })
    expect(packCell(the, 'missing')).toBeUndefined()
    expect(packCell(undefined, 'result')).toBeUndefined()
  })

  it.each([
    ['a single widget', stat('tps'), { widget: stat('tps'), path: 'row' }],
    ['an empty grid', { kind: 'grid', children: [] }, undefined],
  ])('reads a page that is %s as the result cell', (_name, widget, want) => {
    const rows = packRowsOf({ pages: { 'a/x@v0/1/x': { texts: {}, widget } }, runs: {} })
    expect(packCell(rows.pages.get('a/x@v0/1/x'), 'result')).toEqual(want)
    expect(packCell(rows.pages.get('a/x@v0/1/x'), 'subject')).toBeUndefined()
  })

  it('lists the measures a column shows, for the sort menu', () => {
    const rows = packRowsOf({
      pages: {
        'a/x@v0/1/x': page(cell('result', stat('tps'), cell('nested', stat('qps')))),
        'a/y@v0/1/y': page(cell('result', stat('qps'), stat())),
      },
      runs: {},
    })
    expect(packColumnMeasures(rows, 'result')).toEqual(['tps', 'qps'])
    expect(packColumnMeasures(rows, 'subject')).toEqual([])
    expect(packMeasureTitle(rows, 'tps')).toBe('Rate')
    expect(packMeasureTitle(rows, 'qps')).toBe('qps')
  })
})

describe('the key of a test', () => {
  it('is the last part of its address', () => {
    expect(packTestKey('stroppy/postgres-tpcc@v0/0.12.0/tpcc')).toBe('tpcc')
    expect(packTestKey('tpcc')).toBe('tpcc')
  })
})
