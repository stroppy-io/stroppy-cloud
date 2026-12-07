import { describe, expect, it } from 'vitest'
import { applyDrafts, draftsOf, snapshotDrafts } from './drafts'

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

describe('snapshot at editor exit', () => {
  it('includes an edit still in Monaco, including an empty file', () => {
    const saved = { 'new.star': 'content', 'README.md': null }
    expect(
      snapshotDrafts(base, saved, [
        ['tpcc.star', 'x = 42\n'],
        ['new.star', ''],
      ])
    ).toEqual({
      'new.star': '',
      'README.md': null,
      'tpcc.star': 'x = 42\n',
    })
    expect(saved['new.star']).toBe('content')
  })
  it('removes an undone edit without resurrecting a deleted file', () => {
    expect(
      snapshotDrafts(base, { 'tpcc.star': 'old edit', 'README.md': null }, [
        ['tpcc.star', base['tpcc.star']],
        ['README.md', 'text from closing model'],
      ])
    ).toEqual({ 'README.md': null })
  })
})
