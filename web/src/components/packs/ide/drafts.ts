// Drafts are the editor's unsaved work: the package's text files as the
// user holds them, kept per package and base version in the browser
// (IndexedDB), so a reload, a navigation or a closed tab keeps them. A null
// is a deleted file; a path missing here is the registry's file as it is.

export type Drafts = Record<string, string | null>

export interface DraftStore {
  load(key: string): Promise<Drafts>
  save(key: string, drafts: Drafts): Promise<void>
}

export const draftKey = (owner: string, name: string, version: string): string =>
  `${owner}/${name}@${version}`

// applyDrafts is the working set: the base files with the drafts applied
// (a modified or added text in, a deleted file out).
export function applyDrafts(base: Record<string, string>, drafts: Drafts): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [path, text] of Object.entries(base)) {
    const draft = drafts[path]
    if (draft === null) continue
    out[path] = draft ?? text
  }
  for (const [path, draft] of Object.entries(drafts)) {
    if (draft !== null && !(path in base)) out[path] = draft
  }
  return out
}

// draftsOf is the delta of the working files against the base: exactly what
// the store keeps, so a file back at its base text stops being a draft.
export function draftsOf(
  base: Record<string, string>,
  workingFiles: Record<string, string>
): Drafts {
  const out: Drafts = {}
  for (const [path, text] of Object.entries(workingFiles)) {
    if (base[path] !== text) out[path] = text
  }
  for (const path of Object.keys(base)) {
    if (!(path in workingFiles)) out[path] = null
  }
  return out
}

function isDrafts(value: unknown): value is Drafts {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false
  return Object.values(value).every((v) => typeof v === 'string' || v === null)
}

// memoryDrafts keeps drafts for the life of the page (tests, and a browser
// without IndexedDB).
export function memoryDrafts(): DraftStore {
  const store = new Map<string, Drafts>()
  return {
    load: async (key) => store.get(key) ?? {},
    save: async (key, drafts) => {
      store.set(key, drafts)
    },
  }
}

// indexedDrafts keeps drafts in IndexedDB: database `stroppy-packs`, store
// `drafts`, one record per package and base version. A database that cannot
// be opened degrades to memory: the editor works, the drafts last the page.
export function indexedDrafts(): DraftStore {
  const fallback = memoryDrafts()
  const opening = new Promise<IDBDatabase | null>((resolve) => {
    if (typeof indexedDB === 'undefined') {
      resolve(null)
      return
    }
    const request = indexedDB.open('stroppy-packs', 1)
    request.onupgradeneeded = () => request.result.createObjectStore('drafts')
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => resolve(null)
    request.onblocked = () => resolve(null)
  })

  const run = <T>(mode: IDBTransactionMode, op: (store: IDBObjectStore) => IDBRequest<T>) =>
    opening.then(
      (db) =>
        new Promise<T>((resolve, reject) => {
          if (!db) {
            reject(new Error('IndexedDB is unavailable'))
            return
          }
          const request = op(db.transaction('drafts', mode).objectStore('drafts'))
          request.onsuccess = () => resolve(request.result)
          request.onerror = () => reject(request.error ?? new Error('IndexedDB request failed'))
        })
    )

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
  }
}
