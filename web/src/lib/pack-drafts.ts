// The pack editor's drafts in the browser: IndexedDB `stroppy-packs`, store
// `drafts`, one record per user, tenant, package and base version — on a
// shared browser nobody sees or applies another user's or tenant's drafts.
// The store is cleared on logout and when the signed-in user changes.

export type Drafts = Record<string, string | null>

export interface DraftStore {
  load(key: string): Promise<Drafts>
  save(key: string, drafts: Drafts): Promise<void>
  clear(): Promise<void>
}

export const DATABASE = 'stroppy-packs'
export const STORE = 'drafts'
export const SUBJECT_KEY = 'stroppy.pack-drafts.subject'

// draftKey names a record: the user, the tenant, the package, the version.
export const draftKey = (
  subject: string,
  slug: string,
  owner: string,
  name: string,
  version: string
): string => `${subject}/${slug}/${owner}/${name}@${version}`

// memoryDrafts keeps drafts for the life of the page (tests, and a browser
// without IndexedDB).
export function memoryDrafts(): DraftStore {
  const store = new Map<string, Drafts>()
  return {
    load: async (key) => store.get(key) ?? {},
    save: async (key, drafts) => {
      store.set(key, drafts)
    },
    clear: async () => {
      store.clear()
    },
  }
}

// The shape of IndexedDB the store needs: the real database fits it, and so
// does a test's stand-in.
export interface DraftRequest<T> {
  result: T
  addEventListener(type: string, listener: () => void): void
}

export interface DraftDatabase {
  transaction(
    storeName: string,
    mode: IDBTransactionMode
  ): {
    objectStore(name: string): {
      get(key: IDBValidKey): DraftRequest<unknown>
      put(value: unknown, key: IDBValidKey): DraftRequest<IDBValidKey>
      clear(): DraftRequest<undefined>
    }
  }
}

type DraftObjectStore = ReturnType<ReturnType<DraftDatabase['transaction']>['objectStore']>

export type OpenDatabase = () => Promise<DraftDatabase | null>

export function openDatabase(): Promise<DraftDatabase | null> {
  return new Promise((resolve) => {
    if (typeof indexedDB === 'undefined') {
      resolve(null)
      return
    }
    const request = indexedDB.open(DATABASE, 1)
    request.onupgradeneeded = () => request.result.createObjectStore(STORE)
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => resolve(null)
    request.onblocked = () => resolve(null)
  })
}

function isDrafts(value: unknown): value is Drafts {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false
  return Object.values(value).every((v) => typeof v === 'string' || v === null)
}

// indexedDrafts keeps drafts in IndexedDB. A database that cannot be
// opened degrades to memory: the editor works, the drafts last the page.
export function indexedDrafts(open: OpenDatabase = openDatabase): DraftStore {
  const fallback = memoryDrafts()
  const opening = open()

  function run<T>(
    mode: IDBTransactionMode,
    op: (store: DraftObjectStore) => DraftRequest<T>
  ): Promise<T> {
    return opening.then(
      (db) =>
        new Promise<T>((resolve, reject) => {
          if (!db) {
            reject(new Error('IndexedDB is unavailable'))
            return
          }
          const request = op(db.transaction(STORE, mode).objectStore(STORE))
          request.addEventListener('success', () => resolve(request.result))
          request.addEventListener('error', () =>
            reject(new Error('the drafts store refused the request'))
          )
        })
    )
  }

  return {
    load: async (key) => {
      try {
        const value: unknown = await run('readonly', (store) => store.get(key))
        return isDrafts(value) ? value : {}
      } catch {
        return fallback.load(key)
      }
    },
    save: async (key, drafts) => {
      try {
        await run('readwrite', (store) => store.put(drafts, key))
      } catch {
        await fallback.save(key, drafts)
      }
    },
    clear: async () => {
      await fallback.clear()
      await run('readwrite', (store) => store.clear()).catch(() => undefined)
    },
  }
}

// clearPackDrafts forgets every draft of every user: the way out (logout)
// and a user that changed between two editor sessions.
export async function clearPackDrafts(store: DraftStore = indexedDrafts()): Promise<void> {
  await store.clear()
  if (typeof localStorage !== 'undefined') localStorage.removeItem(SUBJECT_KEY)
}

// syncDraftSubject remembers whose drafts the browser holds and clears the
// store when another user signed in since the last editor session.
export async function syncDraftSubject(
  subject: string,
  store: DraftStore = indexedDrafts()
): Promise<void> {
  if (typeof localStorage === 'undefined') return
  const previous = localStorage.getItem(SUBJECT_KEY)
  localStorage.setItem(SUBJECT_KEY, subject)
  if (previous !== null && previous !== subject) await store.clear()
}
