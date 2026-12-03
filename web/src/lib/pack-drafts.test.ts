// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import {
  clearPackDrafts,
  type DraftDatabase,
  type DraftRequest,
  draftKey,
  indexedDrafts,
  memoryDrafts,
  SUBJECT_KEY,
  syncDraftSubject,
} from './pack-drafts'

// fakeDatabase is the slice of IndexedDB the store uses: records by key,
// requests that succeed on the next microtask.
function fakeDatabase(): {
  open: () => Promise<DraftDatabase>
  records: Map<IDBValidKey, unknown>
} {
  const records = new Map<IDBValidKey, unknown>()
  const request = <T>(result: T): DraftRequest<T> => ({
    result,
    addEventListener: (_type, listener) => queueMicrotask(listener),
  })
  const database: DraftDatabase = {
    transaction: () => ({
      objectStore: () => ({
        get: (key) => request(records.get(key)),
        put: (value, key) => {
          records.set(key, value)
          return request(key)
        },
        clear: () => {
          records.clear()
          return request(undefined)
        },
      }),
    }),
  }
  return { open: async () => database, records }
}

describe('the drafts store', () => {
  beforeEach(() => localStorage.clear())

  it('keys a record by user, tenant, package and version', () => {
    expect(draftKey('u-1', 'acme', 'acme', 'demo', '0.1.0')).toBe('u-1/acme/acme/demo@0.1.0')
  })

  it('saves and loads per key and clears everything', async () => {
    const { open, records } = fakeDatabase()
    const store = indexedDrafts(open)
    await store.save('u-1/acme/a/b@1', { 'x.star': 'x\n' })
    await store.save('u-2/acme/a/b@1', { 'y.star': null })
    expect(records.size).toBe(2)
    expect(await store.load('u-1/acme/a/b@1')).toEqual({ 'x.star': 'x\n' })
    expect(await store.load('u-2/acme/a/b@1')).toEqual({ 'y.star': null })
    expect(await store.load('nobody')).toEqual({})
    await store.clear()
    expect(records.size).toBe(0)
  })

  it('degrades to memory when the database cannot be opened', async () => {
    const store = indexedDrafts(async () => null)
    await store.save('k', { 'a.star': 'a\n' })
    expect(await store.load('k')).toEqual({ 'a.star': 'a\n' })
  })

  it('the memory store clears too', async () => {
    const store = memoryDrafts()
    await store.save('k', { 'a.star': 'a\n' })
    await store.clear()
    expect(await store.load('k')).toEqual({})
  })
})

describe('whose drafts the browser holds', () => {
  beforeEach(() => localStorage.clear())

  it('clears the store when another user signed in since the last editor session', async () => {
    const store = memoryDrafts()
    await store.save('u-1/acme/a/b@1', { 'x.star': 'x\n' })
    await syncDraftSubject('u-1', store)
    expect(await store.load('u-1/acme/a/b@1')).toEqual({ 'x.star': 'x\n' })
    expect(localStorage.getItem(SUBJECT_KEY)).toBe('u-1')

    await syncDraftSubject('u-2', store)
    expect(await store.load('u-1/acme/a/b@1')).toEqual({})
    expect(localStorage.getItem(SUBJECT_KEY)).toBe('u-2')

    // The same user again: nothing cleared.
    await store.save('u-2/acme/a/b@1', { 'y.star': 'y\n' })
    await syncDraftSubject('u-2', store)
    expect(await store.load('u-2/acme/a/b@1')).toEqual({ 'y.star': 'y\n' })
  })

  it('the way out forgets every draft and the subject', async () => {
    const store = memoryDrafts()
    await store.save('u-1/acme/a/b@1', { 'x.star': 'x\n' })
    localStorage.setItem(SUBJECT_KEY, 'u-1')
    await clearPackDrafts(store)
    expect(await store.load('u-1/acme/a/b@1')).toEqual({})
    expect(localStorage.getItem(SUBJECT_KEY)).toBeNull()
  })
})
