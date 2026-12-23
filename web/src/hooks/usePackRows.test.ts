import type { Schemas } from '@api/types'
import { noPackRows, type PackRows, packRowKeys } from '@helpers/pack-rows'
import { describe, expect, it } from 'vitest'
import { packRowQueries, packRowsShown } from './usePackRows'

// The `pages.row` of one test: a subject column and a result column.
const page: Schemas['PackRenderPage'] = {
  texts: { 'columns.subject': 'Subject', 'columns.result': 'Result' },
  widget: {
    kind: 'row',
    children: [
      { kind: 'fmt', params: { column: 'subject' } },
      { kind: 'grid', params: { column: 'result' }, children: [{ kind: 'stat', sources: [] }] },
    ],
  },
}
const cells: PackRows = { pages: new Map([['acme/x@1.0.0', page]]), runs: new Map() }

describe('the package cells of a list', () => {
  it('are what the render answered for the runs on it', () => {
    expect(packRowsShown(cells, noPackRows)).toBe(cells)
  })

  // A list that changes its runs reads itself again and only then its cells:
  // from one answer to the next the columns stay, and the list does not go
  // from one kind of table to another at every refresh.
  it('stay what the list had while another answer loads', () => {
    const shown = packRowsShown(noPackRows, cells)

    expect(shown).toBe(cells)
    expect(packRowKeys(shown)).toEqual(['subject', 'result'])
  })

  it('are none before the first answer', () => {
    expect(packRowKeys(packRowsShown(noPackRows, noPackRows))).toEqual([])
  })

  // A finished run's cells do not change: a list with one live run reads
  // only that run often, not every finished run beside it.
  it('read the cells of live runs more often than the finished ones', () => {
    const queries = packRowQueries(
      { slug: 'acme' },
      [
        { id: 'done-1', status: 'completed' },
        { id: 'live-1', status: 'running' },
        { id: 'done-2', status: 'failed' },
      ],
      'en',
      30_000
    )

    expect(queries.map((q) => [q.queryKey.slice(-3), q.refetchInterval])).toEqual([
      [[true, 'en', 'live-1'], 10_000],
      [['en', 'done-1', 'done-2'], 30_000],
    ])
  })
})
