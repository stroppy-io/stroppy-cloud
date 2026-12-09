import { describe, expect, it } from 'vitest'
import { runListSearchSchema, toRunListQuery } from './run-list-search'

describe('the sort of the run list', () => {
  it('sorts by a package measure when the URL names one', () => {
    const search = runListSearchSchema.parse({ sort: 'measure:tpmc', order: 'asc' })
    expect(toRunListQuery(search)).toMatchObject({ sort: 'measure', measure: 'tpmc', order: 'asc' })
  })

  it('keeps the keys of the contract as they are', () => {
    const search = runListSearchSchema.parse({ sort: 'duration' })
    expect(toRunListQuery(search)).toMatchObject({ sort: 'duration', measure: undefined })
  })

  it.each([
    'measure:',
    'measure:TpmC',
    'measure:a-b',
    // A key the contract dropped falls back to the default.
    'qps',
    'nope',
    '',
  ])('falls back to the default sort for %j', (sort) => {
    expect(runListSearchSchema.parse({ sort }).sort).toBe('default')
  })
})
