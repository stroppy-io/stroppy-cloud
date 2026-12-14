import { describe, expect, it } from 'vitest'
import { keepStorageWorking, memoryStorage, type StorageHost } from './storage-fallback'

// The browser's own refusal: Firefox answers a page it keeps no storage for
// with NS_ERROR_FAILURE, on every read and write.
function refused(): StorageHost {
  return {
    get localStorage(): Storage {
      throw new DOMException('Failure', 'NS_ERROR_FAILURE')
    },
    get sessionStorage(): Storage {
      throw new DOMException('Failure', 'NS_ERROR_FAILURE')
    },
  }
}

describe('a storage in memory', () => {
  it('keeps what it is given, like the browser does', () => {
    const storage = memoryStorage()
    expect(storage.length).toBe(0)
    expect(storage.getItem('theme')).toBeNull()

    storage.setItem('theme', 'dark')
    storage.setItem('density', 'compact')
    expect(storage.length).toBe(2)
    expect(storage.key(0)).toBe('theme')
    expect(storage.key(1)).toBe('density')
    expect(storage.key(2)).toBeNull()
    expect(storage.getItem('theme')).toBe('dark')

    storage.removeItem('theme')
    expect(storage.getItem('theme')).toBeNull()

    storage.clear()
    expect(storage.length).toBe(0)
  })
})

describe('a storage the browser refuses', () => {
  it('is replaced by one in memory, under the same name', () => {
    const host = refused()

    expect(keepStorageWorking(host)).toEqual(['localStorage', 'sessionStorage'])

    host.localStorage.setItem('grafana.debug', 'true')
    expect(host.localStorage.getItem('grafana.debug')).toBe('true')
    // One storage for the whole page, not a new one per read.
    expect(host.localStorage.getItem('grafana.debug')).toBe('true')
    expect(host.sessionStorage.length).toBe(0)
  })

  it('leaves a storage the browser gives as it is', () => {
    const storage = memoryStorage()
    const host: StorageHost = { localStorage: storage, sessionStorage: storage }
    storage.setItem('theme', 'light')

    expect(keepStorageWorking(host)).toEqual([])
    expect(host.localStorage).toBe(storage)
    expect(host.localStorage.getItem('theme')).toBe('light')
  })
})
