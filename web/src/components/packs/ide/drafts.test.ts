import { describe, expect, it } from 'vitest'
import { applyDrafts, draftKey, draftsOf, memoryDrafts } from './drafts'

const base = { 'pack.star': 'version = "1.0.0"', 'tpcc.star': 'x = 1\n', 'README.md': 'hi' }

describe('drafts', () => {
  it('keys the store by package and base version', () => {
    expect(draftKey('acme', 's3-compat', '0.1.0')).toBe('acme/s3-compat@0.1.0')
  })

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

  it('round-trips through the memory store and forgets nothing on reload of the key', async () => {
    const store = memoryDrafts()
    expect(await store.load('k')).toEqual({})
    await store.save('k', { 'a.star': 'a\n' })
    expect(await store.load('k')).toEqual({ 'a.star': 'a\n' })
    await store.save('k', {})
    expect(await store.load('k')).toEqual({})
  })
})
