/** The storages of one page, as the browser gives them. */
export type StorageHost = Pick<Window, 'localStorage' | 'sessionStorage'>

type StorageName = 'localStorage' | 'sessionStorage'

const STORAGES: readonly StorageName[] = ['localStorage', 'sessionStorage']

// A storage in the page's memory: what it keeps lives until the tab closes.
export function memoryStorage(): Storage {
  const entries = new Map<string, string>()
  return {
    get length() {
      return entries.size
    },
    key: (index) => [...entries.keys()][index] ?? null,
    getItem: (key) => entries.get(key) ?? null,
    setItem: (key, value) => {
      entries.set(key, value)
    },
    removeItem: (key) => {
      entries.delete(key)
    },
    clear: () => entries.clear(),
  }
}

// The browser may refuse a page its storage: site data blocked for the
// address, a profile that keeps none. A library that reads it while its
// modules load — Grafana does — then stops the whole console on a blank page.
// A refused storage is replaced by one in memory under the same name: the
// console opens and works, and what it would have kept lives until the tab
// closes.
export function keepStorageWorking(host: StorageHost = window): StorageName[] {
  const replaced: StorageName[] = []
  for (const name of STORAGES) {
    try {
      // A read of one key, as a library reads it: the refusal answers that.
      void host[name]['stroppy.storage']
    } catch {
      const kept = memoryStorage()
      Object.defineProperty(host, name, { configurable: true, get: () => kept })
      replaced.push(name)
    }
  }
  return replaced
}
