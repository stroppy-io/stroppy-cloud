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
const cells: PackRows = { pages: new Map([['acme/x@v0/x', page]]), runs: new Map() }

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

  it('read the cells of live runs more often than the rest', () => {
    const live = packRowQueries({ slug: 'acme' }, ['run-1'], 'en', true, 30_000)[0]
    const finished = packRowQueries({ slug: 'acme' }, ['run-1'], 'en', false, 30_000)[0]

    expect(live?.refetchInterval).toBe(10_000)
    expect(finished?.refetchInterval).toBe(30_000)
  })
})
