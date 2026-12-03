import { describe, expect, it } from 'vitest'
import { applyDrafts, draftsOf } from './drafts'

const base = { 'pack.star': 'version = "1.0.0"', 'tpcc.star': 'x = 1\n', 'README.md': 'hi' }

describe('drafts', () => {
  it('applies modified, added and deleted files to the base', () => {
    const working = applyDrafts(base, {
      'tpcc.star': 'x = 2\n',
      'new.star': 'y = 3\n',
      'README.md': null,
    })
    expect(working).toEqual({
      'pack.star': 'version = "1.0.0"',
      'tpcc.star': 'x = 2\n',
      'new.star': 'y = 3\n',
    })
  })

  it('keeps only the files that differ from the base', () => {
    expect(draftsOf(base, { ...base, 'tpcc.star': 'x = 2\n', 'new.star': 'y = 3\n' })).toEqual({
      'tpcc.star': 'x = 2\n',
      'new.star': 'y = 3\n',
    })
    expect(draftsOf(base, { 'pack.star': base['pack.star'] })).toEqual({
      'README.md': null,
      'tpcc.star': null,
    })
  })
})
