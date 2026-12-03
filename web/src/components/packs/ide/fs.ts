// The package's files as the workbench's file system. Paths are the
// language server's: /packs/<owner>/<name>@v0/<version>/<file>. The package
// under the editor is writable (its drafts are the browser's), its
// dependencies are read-only and fetched from the registry when a jump
// first needs them, and the workspace file is served here too.

import { Emitter, Event } from '@codingame/monaco-vscode-api/vscode/vs/base/common/event'
import {
  Disposable,
  type IDisposable,
} from '@codingame/monaco-vscode-api/vscode/vs/base/common/lifecycle'
import { URI } from '@codingame/monaco-vscode-api/vscode/vs/base/common/uri'
import {
  FileChangeType,
  FilePermission,
  FileSystemProviderCapabilities,
  FileSystemProviderError,
  FileSystemProviderErrorCode,
  FileType,
  type IFileChange,
  type IFileDeleteOptions,
  type IFileOverwriteOptions,
  type IFileSystemProviderWithFileReadWriteCapability,
  type IFileWriteOptions,
  type IStat,
} from '@codingame/monaco-vscode-files-service-override'
import { dependencyOf, isTextFile } from '../fileCodec'
import { type Drafts, draftsOf } from './drafts'

export type FileMap = Record<string, Uint8Array>

export interface Dependency {
  owner: string
  name: string
  version: string
}

export type DependencyLoader = (dependency: Dependency) => Promise<FileMap>

export interface OpenedPackage {
  owner: string
  name: string
  version: string
  root: string
  files: FileMap
  drafts: Drafts
  readonly: boolean
}

interface Entry {
  bytes: Uint8Array
  readonly: boolean
  mtime: number
}

export interface DraftChange {
  path: string
  // The file's text, null when deleted.
  text: string | null
}

const PACKS = '/packs/'
export const WORKSPACE_FILE = '/packs/stroppy.code-workspace'

const encoder = new TextEncoder()
const decoder = new TextDecoder()

function notFound(resource: URI): FileSystemProviderError {
  return FileSystemProviderError.create(
    `${resource.path} not found`,
    FileSystemProviderErrorCode.FileNotFound
  )
}

function readonly(resource: URI): FileSystemProviderError {
  return FileSystemProviderError.create(
    `${resource.path} is read-only`,
    FileSystemProviderErrorCode.NoPermissions
  )
}

// packageRoot is where a session's package lives in the workbench's file
// system: the language server's path convention.
export function packageRoot(session: { owner: string; name: string; version: string }): string {
  return `${PACKS}${session.owner}/${session.name}@v0/${session.version}`
}

// isOpenFor tells whether the files under the editor are the session's: a
// check, a publish or a run must never touch another package's files or
// send them through another tenant's session.
export function isOpenFor(
  fs: { root: string | null },
  session: { owner: string; name: string; version: string }
): boolean {
  return fs.root === packageRoot(session)
}

// workspaceContent is the multi-root workspace file: one folder, the package.
export function workspaceContent(pkg: { root: string; owner: string; name: string }): string {
  return JSON.stringify(
    { folders: [{ path: pkg.root, name: `${pkg.owner}/${pkg.name}` }] },
    null,
    2
  )
}

export class PackFileSystem
  extends Disposable
  implements IFileSystemProviderWithFileReadWriteCapability
{
  readonly capabilities = FileSystemProviderCapabilities.FileReadWrite

  private readonly changeEmitter = new Emitter<readonly IFileChange[]>()
  readonly onDidChangeFile = this.changeEmitter.event
  // The capabilities never change.
  readonly onDidChangeCapabilities: Event<void> = Event.None

  private readonly draftEmitter = new Emitter<DraftChange>()
  // onDraftChange hears every write, delete and rename under the package.
  readonly onDraftChange = this.draftEmitter.event

  private readonly entries = new Map<string, Entry>()
  private readonly loadedRoots = new Set<string>()
  private pkg: OpenedPackage | null = null
  // The session's dependency loader: set with the package it belongs to.
  private loadDependency: DependencyLoader = async () => ({})

  // openPackage makes a package the one under the editor — its base files
  // with the drafts applied, its own loader for dependencies (the loader
  // carries the session: the tenant, the credentials). The previous
  // package's files leave with a change event; nothing of it stays.
  openPackage(pkg: OpenedPackage, loadDependency: DependencyLoader): void {
    const before = [...this.entries.keys()].filter((path) => path !== WORKSPACE_FILE)
    this.entries.clear()
    this.pkg = pkg
    this.loadDependency = loadDependency
    this.loadedRoots.clear()
    this.loadedRoots.add(pkg.root)

    for (const [path, bytes] of Object.entries(pkg.files)) {
      const draft = pkg.drafts[path]
      if (draft === null) continue
      this.put(`${pkg.root}/${path}`, draft === undefined ? bytes : encoder.encode(draft), {
        readonly: pkg.readonly,
        mtime: draft === undefined ? 0 : Date.now(),
      })
    }
    for (const [path, draft] of Object.entries(pkg.drafts)) {
      if (draft !== null && !(path in pkg.files)) {
        this.put(`${pkg.root}/${path}`, encoder.encode(draft), {
          readonly: pkg.readonly,
          mtime: Date.now(),
        })
      }
    }
    this.put(WORKSPACE_FILE, encoder.encode(workspaceContent(pkg)), { readonly: true, mtime: 0 })

    // The base version's files beside the package, read-only: the original
    // side of a review's diff.
    for (const [path, bytes] of Object.entries(pkg.files)) {
      this.put(`${pkg.root}.base/${path}`, bytes, { readonly: true, mtime: 0 })
    }

    this.fire([
      ...before.map((path) => ({ type: FileChangeType.DELETED, resource: URI.file(path) })),
      ...[...this.entries.keys()].map((path) => ({
        type: FileChangeType.ADDED,
        resource: URI.file(path),
      })),
    ])
  }

  // packageRoot is the folder under the editor.
  get root(): string | null {
    return this.pkg?.root ?? null
  }

  // textFiles is the package as the registry's check and publish take it:
  // every text file by path, drafts applied.
  textFiles(): Record<string, string> {
    const out: Record<string, string> = {}
    const pkg = this.pkg
    if (!pkg) return out
    for (const [path, entry] of this.entries) {
      if (!path.startsWith(`${pkg.root}/`) || !isTextFile(path)) continue
      out[path.slice(pkg.root.length + 1)] = decoder.decode(entry.bytes)
    }
    return out
  }

  // drafts is the current delta against the base.
  drafts(): Drafts {
    const pkg = this.pkg
    if (!pkg) return {}
    const base: Record<string, string> = {}
    for (const [path, bytes] of Object.entries(pkg.files)) {
      if (isTextFile(path)) base[path] = decoder.decode(bytes)
    }
    return draftsOf(base, this.textFiles())
  }

  // discard puts a file back to the registry's text (or removes it when the
  // base does not have it).
  async discard(path: string): Promise<void> {
    const pkg = this.pkg
    if (!pkg) return
    const full = `${pkg.root}/${path}`
    const base = pkg.files[path]
    if (base === undefined) this.entries.delete(full)
    else this.put(full, base, { readonly: pkg.readonly, mtime: 0 })
    this.fire([{ type: FileChangeType.UPDATED, resource: URI.file(full) }])
    this.draftsChanged(path, base === undefined ? null : decoder.decode(base))
  }

  async stat(resource: URI): Promise<IStat> {
    const entry = await this.lookup(resource.path)
    if (entry) {
      const stat: IStat = {
        type: FileType.File,
        ctime: 0,
        mtime: entry.mtime,
        size: entry.bytes.length,
      }
      return entry.readonly ? { ...stat, permissions: FilePermission.Readonly } : stat
    }
    if (await this.isDirectory(resource.path)) {
      return { type: FileType.Directory, ctime: 0, mtime: 0, size: 0 }
    }
    throw notFound(resource)
  }

  async readdir(resource: URI): Promise<[string, FileType][]> {
    await this.ensureDependency(resource.path)
    const prefix = resource.path.endsWith('/') ? resource.path : `${resource.path}/`
    const children = new Map<string, FileType>()
    for (const path of this.entries.keys()) {
      if (!path.startsWith(prefix)) continue
      const rest = path.slice(prefix.length)
      const name = rest.split('/')[0]
      if (!name) continue
      children.set(name, rest.includes('/') ? FileType.Directory : FileType.File)
    }
    if (children.size === 0 && !(await this.isDirectory(resource.path))) throw notFound(resource)
    return [...children]
  }

  async readFile(resource: URI): Promise<Uint8Array> {
    const entry = await this.lookup(resource.path)
    if (!entry) throw notFound(resource)
    return entry.bytes
  }

  async writeFile(resource: URI, content: Uint8Array, _options: IFileWriteOptions): Promise<void> {
    const existing = await this.lookup(resource.path)
    if (existing?.readonly) throw readonly(resource)
    if (!this.writable(resource.path)) throw notFound(resource)
    this.put(resource.path, content, { readonly: false, mtime: Date.now() })
    this.fire([{ type: existing ? FileChangeType.UPDATED : FileChangeType.ADDED, resource }])
    this.draftsChanged(this.relative(resource.path), decoder.decode(content))
  }

  // Directories exist by their files; creating one is the first file in it.
  async mkdir(): Promise<void> {}

  async delete(resource: URI, _options: IFileDeleteOptions): Promise<void> {
    const entry = await this.lookup(resource.path)
    if (!entry) throw notFound(resource)
    if (entry.readonly || !this.writable(resource.path)) throw readonly(resource)
    const prefix = resource.path.endsWith('/') ? resource.path : `${resource.path}/`
    const gone = [...this.entries.keys()].filter(
      (path) => path === resource.path || path.startsWith(prefix)
    )
    for (const path of gone) this.entries.delete(path)
    this.fire(gone.map((path) => ({ type: FileChangeType.DELETED, resource: URI.file(path) })))
    for (const path of gone) this.draftsChanged(this.relative(path), null)
  }

  async rename(from: URI, to: URI, _options: IFileOverwriteOptions): Promise<void> {
    const entry = await this.lookup(from.path)
    if (!entry || entry.readonly) throw readonly(from)
    if (!this.writable(to.path)) throw readonly(to)
    this.entries.delete(from.path)
    this.put(to.path, entry.bytes, { readonly: false, mtime: Date.now() })
    this.fire([
      { type: FileChangeType.DELETED, resource: from },
      { type: FileChangeType.ADDED, resource: to },
    ])
    this.draftsChanged(this.relative(from.path), null)
    this.draftsChanged(this.relative(to.path), decoder.decode(entry.bytes))
  }

  // Nothing outside changes these files; the events come from the writes.
  watch(): IDisposable {
    return Disposable.None
  }

  private put(path: string, bytes: Uint8Array, entry: { readonly: boolean; mtime: number }): void {
    this.entries.set(path, { bytes, readonly: entry.readonly, mtime: entry.mtime })
  }

  private fire(changes: IFileChange[]): void {
    if (changes.length > 0) this.changeEmitter.fire(changes)
  }

  private draftsChanged(path: string, text: string | null): void {
    this.draftEmitter.fire({ path, text })
  }

  private relative(path: string): string {
    const pkg = this.pkg
    return pkg && path.startsWith(`${pkg.root}/`) ? path.slice(pkg.root.length + 1) : path
  }

  // writable is whether a path is the package's own (or a new file in it).
  private writable(path: string): boolean {
    const pkg = this.pkg
    return pkg !== null && !pkg.readonly && path.startsWith(`${pkg.root}/`)
  }

  private async lookup(path: string): Promise<Entry | undefined> {
    const entry = this.entries.get(path)
    if (entry) return entry
    await this.ensureDependency(path)
    return this.entries.get(path)
  }

  // ensureDependency fetches a dependency the first time a path under it is
  // asked for; its files are then read-only entries.
  private async ensureDependency(path: string): Promise<void> {
    const pkg = this.pkg
    if (
      !pkg ||
      !path.startsWith(PACKS) ||
      path.startsWith(`${pkg.root}/`) ||
      path === WORKSPACE_FILE
    )
      return
    const dependency = dependencyOf(path, pkg.root)
    if (!dependency) return
    const root = `${PACKS}${dependency.owner}/${dependency.name}@v0/${dependency.version}`
    if (this.loadedRoots.has(root)) return
    this.loadedRoots.add(root)
    const files = await this.loadDependency(dependency)
    for (const [name, bytes] of Object.entries(files)) {
      this.put(`${root}/${name}`, bytes, { readonly: true, mtime: 0 })
    }
  }

  private async isDirectory(path: string): Promise<boolean> {
    if (path === '/' || path === PACKS) return true
    await this.ensureDependency(path)
    const prefix = path.endsWith('/') ? path : `${path}/`
    for (const entry of this.entries.keys()) {
      if (entry.startsWith(prefix)) return true
    }
    return this.loadedRoots.has(path)
  }
}
