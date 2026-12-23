// The editor's session: what is open where, the problems, the tests, the
// language server's state — one store the shell's components read through
// useIde, and the verbs they call. It owns the Monaco editors of the
// groups (the components give it their elements), the models' references
// (autosaved into the package's file system, whose writes are the drafts),
// the platform's locked lines and the test icons in the gutter.

import { errorText, isApiError } from '@api/errors'
import type { PublishFile } from '@api/queries/packs'
import { createModelReference } from '@codingame/monaco-vscode-api/monaco'
import * as monaco from '@codingame/monaco-vscode-editor-api'
import { type DraftStore, type Drafts, draftKey } from '@lib/pack-drafts'
import * as vscode from 'vscode'
import { publishFiles } from '../fileCodec'
import { checkText } from './checks'
import { snapshotDrafts } from './drafts'
import type { PackageMount, PackFileSystem } from './fs'
import { LANGUAGE_ID, LOCKED_LINES, type LockedLine } from './lsp'
import type { Translate } from './manifest'
import { manifestFile } from './manifest-file'
import { type ChangedPath, changedPaths, publishTexts } from './publish'
import type { LinkState } from './reconnect'
import { type FindOptions, replaceIn } from './search'
import type { Opener, Place } from './services'
import { type Outline, outlineOf } from './symbols'
import {
  type CheckResult,
  type DiscoveredTest,
  discoverTests,
  type TestCase,
  testKey,
} from './testing'
import { parentOf } from './tree'

export interface DependencyInfo {
  owner: string
  name: string
  version: string
  files: string[]
}

// PackSession is what the page gives the editor: the package, the
// registry as verbs and the page's reactions.
export interface PackSession {
  mount: PackageMount
  // The signed-in user: the drafts are theirs alone.
  subject: string
  slug: string
  owner: string
  name: string
  version: string
  // The latest release and every published version: the publish dialog's
  // choices.
  latest: string
  versions: string[]
  readonly: boolean
  t: Translate
  // The registry's files of the base version, as the publish body takes them.
  originals: Record<string, PublishFile>
  baseTexts: Record<string, string>
  // versionTexts is another version's text files, to compare against.
  versionTexts: (version: string) => Promise<Record<string, string>>
  drafts: DraftStore
  dependencies: DependencyInfo[]
  check: (files: Record<string, string>, runTests: boolean, tests: string[]) => Promise<CheckResult>
  publish: (body: Record<string, PublishFile>) => Promise<CheckResult>
  // layout keeps what was open across reloads (localStorage on the page).
  layout: { load: () => SavedLayout | null; save: (layout: SavedLayout) => void }
}

export interface SavedLayout {
  tabs: string[][]
  active: (string | null)[]
  side: SidePanel | null
  bottom: BottomPanel | null
}

// LanguageServer is the part of the language client the editor asks
// directly: symbols, workspace symbols, the locked lines.
export interface LanguageServer {
  sendRequest<R>(method: string, params: object): Promise<R>
}

export type SidePanel = 'project' | 'structure'
export type BottomPanel = 'problems' | 'run' | 'find'
export type LspState = LinkState
export type Severity = 'error' | 'warning' | 'info'

export interface Group {
  // Full paths in the file system (/packs/<owner>/<name>@vN/<version>/<file>).
  tabs: string[]
  active: string | null
}

export interface Problem {
  path: string
  line: number
  column: number
  // code is the finding's code (a publication check, a syntax error).
  code: string
  message: string
  severity: Severity
  source: string
}

export interface TestRun {
  status: 'idle' | 'running' | 'done' | 'failed'
  // The selectors of the last run (empty: every case).
  selection: string[]
  results: Record<string, TestCase>
  error: string | null
}

export interface IdeState {
  files: string[]
  // The package's text files as they are now, by path in the package.
  texts: Record<string, string>
  drafts: Drafts
  dependencies: DependencyInfo[]
  groups: Group[]
  activeGroup: number
  side: SidePanel | null
  bottom: BottomPanel | null
  problems: Problem[]
  tests: DiscoveredTest[]
  run: TestRun
  checking: boolean
  lsp: LspState
  cursor: { line: number; column: number } | null
  outline: Outline[]
  recent: string[]
}

// Classes are the page's styles for what the controller draws inside the
// editors: the gutter's test icons and the locked lines.
export interface Classes {
  runGlyph: string
  passedGlyph: string
  failedGlyph: string
  lockedZone: string
}

type ModelRef = Awaited<ReturnType<typeof createModelReference>>

interface Position {
  path: string
  line: number
  column: number
}

const AUTOSAVE_MS = 300
const REFRESH_MS = 400
const RECENT_MAX = 30
const HISTORY_MAX = 100

export class IdeController {
  private disposed = false
  private readonly contentListeners = new Map<string, { dispose(): void }>()
  private state: IdeState
  private readonly listeners = new Set<() => void>()
  private readonly disposables: { dispose(): void }[] = []
  private readonly refs = new Map<string, ModelRef>()
  private readonly saves = new Map<string, ReturnType<typeof setTimeout>>()
  private readonly editors: (monaco.editor.IStandaloneCodeEditor | null)[] = [null, null]
  private readonly editorDisposables: { dispose(): void }[][] = [[], []]
  private readonly viewStates = new Map<string, monaco.editor.ICodeEditorViewState | null>()
  private readonly zones: string[][] = [[], []]
  private readonly glyphs: (monaco.editor.IEditorDecorationsCollection | null)[] = [null, null]
  private readonly refreshTimers: (ReturnType<typeof setTimeout> | undefined)[] = [
    undefined,
    undefined,
  ]
  private readonly checks: vscode.DiagnosticCollection
  private history: Position[] = []
  private historyAt = -1
  private server: LanguageServer | null = null
  private classes: Classes | null = null
  private draftTimer: ReturnType<typeof setTimeout> | undefined

  constructor(
    readonly session: PackSession,
    private readonly fs: PackFileSystem,
    setOpener: (opener: Opener | null) => void
  ) {
    const texts = fs.textFiles()
    const saved = session.layout.load()
    const known = (path: string): boolean => this.isPackagePath(path) && fs.has(path)
    const groups = (saved?.tabs ?? [[]])
      .map((tabs, index) => {
        const open = tabs.filter(known)
        const active = saved?.active[index] ?? null
        return { tabs: open, active: active && open.includes(active) ? active : (open[0] ?? null) }
      })
      .filter((group, index) => index === 0 || group.tabs.length > 0)
    this.state = {
      files: fs.files(),
      texts,
      drafts: fs.drafts(),
      dependencies: session.dependencies,
      groups: groups.length > 0 ? groups : [{ tabs: [], active: null }],
      activeGroup: 0,
      side: saved ? saved.side : 'project',
      bottom: saved ? saved.bottom : null,
      problems: [],
      tests: discoverTests(texts),
      run: { status: 'idle', selection: [], results: {}, error: null },
      checking: false,
      lsp: 'connecting',
      cursor: null,
      outline: [],
      recent: [],
    }
    if (this.state.groups[0]?.tabs.length === 0) {
      const first = manifestFile(texts) ?? Object.keys(texts).sort()[0]
      if (first) this.state.groups[0] = { tabs: [this.full(first)], active: this.full(first) }
    }

    this.checks = vscode.languages.createDiagnosticCollection('stroppy.pack')
    this.disposables.push(this.checks)
    this.disposables.push(vscode.languages.onDidChangeDiagnostics(() => this.collectProblems()))
    this.disposables.push(
      fs.onDraftChange(() => {
        if (!this.live()) return
        const texts = fs.textFiles()
        this.set({ texts, drafts: fs.drafts(), tests: discoverTests(texts) })
        this.refreshGlyphs()
        clearTimeout(this.draftTimer)
        this.draftTimer = setTimeout(() => void this.saveDrafts(), AUTOSAVE_MS)
      })
    )
    this.disposables.push(
      fs.onDidChangeFile(() => {
        if (!this.live()) return
        const files = fs.files()
        if (files.join('\n') !== this.state.files.join('\n')) this.set({ files })
      })
    )

    setOpener((path, at, sideBySide) => this.openReference(path, at, sideBySide))
    this.disposables.push({
      dispose: () => {
        if (session.mount.current()) setOpener(null)
      },
    })
  }

  // —— the store ——

  getState = (): IdeState => this.state

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener)
    return () => this.listeners.delete(listener)
  }

  private live(): boolean {
    return !this.disposed && this.session.mount.current()
  }

  private requireMount(): void {
    if (!this.live()) throw new Error(this.session.t('packs.ide.wrongPackage'))
  }

  private set(next: Partial<IdeState>): void {
    if (!this.live()) return
    this.state = { ...this.state, ...next }
    for (const listener of this.listeners) listener()
    if ('groups' in next || 'side' in next || 'bottom' in next) {
      this.session.layout.save({
        tabs: this.state.groups.map((group) => group.tabs),
        active: this.state.groups.map((group) => group.active),
        side: this.state.side,
        bottom: this.state.bottom,
      })
    }
  }

  // —— paths ——

  get root(): string {
    return this.session.mount.root
  }

  // full is a package file's path in the file system.
  full = (file: string): string => `${this.root}/${file}`

  // relative is a package path's file name in the package; a dependency's
  // path stays whole.
  relative = (path: string): string =>
    this.isPackagePath(path) ? path.slice(this.root.length + 1) : path

  isPackagePath = (path: string): boolean => path.startsWith(`${this.root}/`)

  // label is how a path reads in tabs and lists: the package's own files
  // by name, a dependency's as owner/name/file.
  label = (path: string): string => {
    if (this.isPackagePath(path)) return this.relative(path)
    const m = /^\/packs\/([^/]+)\/([^@]+)@v\d+\/[^/]+\/(.+)$/.exec(path)
    if (m) return `${m[1]}/${m[2]}/${m[3]}`
    // A core module's stub: by the module it renders (@stand.star).
    return path.startsWith('/abi/') ? path.slice('/abi/'.length) : path
  }

  isWritable = (path: string): boolean => !this.session.readonly && this.isPackagePath(path)

  // texts is the package's text files as they are now.
  texts = (): Record<string, string> => this.state.texts

  // ownTexts is what a check, a run or a publish sends: the session's own
  // files, never another package's that took the file system over (the
  // file system is the application's; a late verb of a left session must
  // not send the next session's files through its tenant).
  private ownTexts(): Record<string, string> {
    this.requireMount()
    return this.fs.textFiles()
  }

  // —— panels ——

  toggleSide = (panel: SidePanel): void => {
    this.set({ side: this.state.side === panel ? null : panel })
  }

  toggleBottom = (panel: BottomPanel): void => {
    this.set({ bottom: this.state.bottom === panel ? null : panel })
  }

  showBottom = (panel: BottomPanel): void => this.set({ bottom: panel })

  hideTools = (): void => {
    this.set({ side: null, bottom: null })
    this.focus()
  }

  // —— editors ——

  // attach creates a group's editor in the element the component gives;
  // detach disposes it when the component goes.
  attach(group: number, element: HTMLElement): void {
    this.detach(group)
    const editor = monaco.editor.create(element, {
      model: null,
      automaticLayout: true,
      glyphMargin: true,
      fixedOverflowWidgets: true,
      lineNumbersMinChars: 3,
      folding: true,
      renderLineHighlight: 'all',
      scrollbar: { verticalScrollbarSize: 10, horizontalScrollbarSize: 10 },
      readOnlyMessage: { value: this.session.t('packs.ide.readonly.message') },
    })
    this.editors[group] = editor
    this.glyphs[group] = editor.createDecorationsCollection()
    const own = this.editorDisposables[group] ?? []
    this.editorDisposables[group] = own
    own.push(
      editor.onDidFocusEditorText(() => {
        if (this.state.activeGroup !== group) this.set({ activeGroup: group })
        this.updateCursor(editor)
      }),
      editor.onDidChangeCursorPosition(() => {
        if (this.state.activeGroup === group) this.updateCursor(editor)
      }),
      editor.onDidChangeModelContent(() => this.scheduleRefresh(group)),
      editor.onMouseDown((event) => {
        if (event.target.type !== monaco.editor.MouseTargetType.GUTTER_GLYPH_MARGIN) return
        const line = event.target.position?.lineNumber
        const path = editor.getModel()?.uri.path
        if (!line || !path) return
        const test = this.state.tests.find(
          (candidate) => this.full(candidate.file) === path && candidate.line === line
        )
        if (test) void this.runTests([testKey(test.file, test.name)])
      })
    )
    const active = this.state.groups[group]?.active
    if (active) void this.show(group, active)
  }

  detach(group: number): void {
    const editor = this.editors[group]
    if (!editor) return
    this.saveViewState(group)
    for (const disposable of (this.editorDisposables[group] ?? []).splice(0)) disposable.dispose()
    clearTimeout(this.refreshTimers[group])
    this.glyphs[group] = null
    this.zones[group] = []
    editor.dispose()
    this.editors[group] = null
  }

  // layout measures a group's editor against its element again: the
  // component calls it when the island around the editor changes size.
  layout = (group: number): void => {
    this.editors[group]?.layout()
  }

  editorOf(group: number): monaco.editor.IStandaloneCodeEditor | null {
    return this.editors[group] ?? null
  }

  activeEditor(): monaco.editor.IStandaloneCodeEditor | null {
    return this.editorOf(this.state.activeGroup)
  }

  activePath(): string | null {
    return this.state.groups[this.state.activeGroup]?.active ?? null
  }

  focus = (): void => this.activeEditor()?.focus()

  private updateCursor(editor: monaco.editor.ICodeEditor): void {
    const position = editor.getPosition()
    this.set({ cursor: position ? { line: position.lineNumber, column: position.column } : null })
  }

  // —— opening ——

  // open shows a path in a group (the active one by default), at a 1-based
  // position when given, and makes it the active tab.
  open = async (
    path: string,
    options: { group?: number; line?: number; column?: number; focus?: boolean } = {}
  ): Promise<monaco.editor.ICodeEditor | undefined> => {
    const group = Math.min(options.group ?? this.state.activeGroup, this.state.groups.length - 1)
    this.recordPosition()
    const groups = this.state.groups.map((current, index) =>
      index === group
        ? {
            tabs: current.tabs.includes(path) ? current.tabs : [...current.tabs, path],
            active: path,
          }
        : current
    )
    const recent = [path, ...this.state.recent.filter((other) => other !== path)].slice(
      0,
      RECENT_MAX
    )
    this.set({ groups, activeGroup: group, recent })
    const editor = await this.show(group, path)
    if (editor && options.line) {
      const position = { lineNumber: options.line, column: options.column ?? 1 }
      editor.setPosition(position)
      editor.revealPositionInCenterIfOutsideViewport(position)
    }
    if (editor && options.focus !== false) editor.focus()
    this.recordPosition()
    return editor
  }

  // openReference is where a jump of the language features lands.
  private async openReference(
    path: string,
    at: Place | undefined,
    sideBySide: boolean
  ): Promise<void> {
    const group = sideBySide ? this.splitTarget() : this.state.activeGroup
    await this.open(path, { group, line: at?.line, column: at?.column })
  }

  private splitTarget(): number {
    if (this.state.groups.length === 1) {
      this.set({ groups: [...this.state.groups, { tabs: [], active: null }] })
    }
    return this.state.activeGroup === 0 ? 1 : 0
  }

  private async show(group: number, path: string): Promise<monaco.editor.ICodeEditor | undefined> {
    await this.reference(path)
    const editor = this.editors[group]
    const model = this.modelOf(path)
    if (!editor || !model) return editor ?? undefined
    if (editor.getModel() !== model) {
      this.saveViewState(group)
      editor.setModel(model)
      editor.updateOptions({ readOnly: !this.isWritable(path) })
      const state = this.viewStates.get(`${group}:${path}`)
      if (state) editor.restoreViewState(state)
      this.zones[group] = []
      this.refresh(group)
    }
    if (this.state.activeGroup === group) this.updateCursor(editor)
    return editor
  }

  private saveViewState(group: number): void {
    const editor = this.editors[group]
    const path = editor?.getModel()?.uri.path
    if (editor && path) this.viewStates.set(`${group}:${path}`, editor.saveViewState())
  }

  // modelOf is a held path's model, typed by the editor API the editors
  // are made with (the reference's own model type is the services' view of
  // the same object).
  private modelOf(path: string): monaco.editor.ITextModel | null {
    return this.refs.has(path) ? monaco.editor.getModel(monaco.Uri.file(path)) : null
  }

  // reference holds a path's model while any group has it open; a
  // writable one saves itself a moment after each change.
  private async reference(path: string): Promise<ModelRef | undefined> {
    if (!this.live()) return undefined
    const held = this.refs.get(path)
    if (held) return held
    let ref: ModelRef
    try {
      ref = await createModelReference(monaco.Uri.file(path))
    } catch {
      return undefined
    }
    if (!this.live()) {
      ref.dispose()
      return undefined
    }
    const raced = this.refs.get(path)
    if (raced) {
      ref.dispose()
      return raced
    }
    this.refs.set(path, ref)
    const model = this.modelOf(path)
    if (model && this.isWritable(path)) {
      this.contentListeners.set(
        path,
        model.onDidChangeContent(() => {
          if (!this.live()) return
          clearTimeout(this.saves.get(path))
          this.saves.set(
            path,
            setTimeout(() => {
              if (this.live()) void ref.object.save()
            }, AUTOSAVE_MS)
          )
        })
      )
    }
    return ref
  }

  private async release(path: string): Promise<void> {
    if (this.state.groups.some((group) => group.tabs.includes(path))) return
    const ref = this.refs.get(path)
    if (!ref) return
    if (this.saves.has(path)) {
      clearTimeout(this.saves.get(path))
      this.saves.delete(path)
      if (this.live()) await ref.object.save()
    }
    if (this.refs.get(path) !== ref || this.state.groups.some((group) => group.tabs.includes(path)))
      return
    this.contentListeners.get(path)?.dispose()
    this.contentListeners.delete(path)
    this.refs.delete(path)
    ref.dispose()
  }

  // flush saves every pending change now: a check, a run or a publish
  // reads the file system.
  private async flush(): Promise<void> {
    this.requireMount()
    const pending = [...this.saves.entries()]
    this.saves.clear()
    for (const [path, timer] of pending) {
      clearTimeout(timer)
      this.requireMount()
      await this.refs.get(path)?.object.save()
    }
  }

  // —— tabs ——

  activate = (group: number, path: string): void => void this.open(path, { group })

  close = async (group: number, path: string): Promise<void> => {
    const current = this.state.groups[group]
    if (!current) return
    const index = current.tabs.indexOf(path)
    const tabs = current.tabs.filter((tab) => tab !== path)
    const active =
      current.active === path ? (tabs[Math.min(index, tabs.length - 1)] ?? null) : current.active
    let groups = this.state.groups.map((other, at) => (at === group ? { tabs, active } : other))
    let activeGroup = this.state.activeGroup
    if (groups.length > 1 && tabs.length === 0) {
      groups = groups.filter((_, at) => at !== group)
      activeGroup = 0
    }
    this.viewStates.delete(`${group}:${path}`)
    this.set({ groups, activeGroup })
    await this.release(path)
    const shown = groups[activeGroup]?.active
    if (shown) void this.show(activeGroup, shown)
  }

  closeActive = (): void => {
    const path = this.activePath()
    if (path) void this.close(this.state.activeGroup, path)
  }

  closeOthers = async (group: number, path: string): Promise<void> => {
    for (const other of this.state.groups[group]?.tabs ?? []) {
      if (other !== path) await this.close(group, other)
    }
  }

  // split opens the active tab in a second group beside the first.
  split = (): void => {
    const path = this.activePath()
    if (!path) return
    void this.open(path, { group: this.splitTarget() })
  }

  // moveTab carries a tab to the other group (a drag between groups).
  moveTab = async (path: string, from: number, to: number): Promise<void> => {
    if (from === to) return
    if (to >= this.state.groups.length) this.splitTarget()
    await this.open(path, { group: to })
    await this.close(from, path)
  }

  // —— navigation ——

  private recordPosition(): void {
    const path = this.activePath()
    const position = this.activeEditor()?.getPosition()
    if (!path || !position) return
    const here = { path, line: position.lineNumber, column: position.column }
    const last = this.history[this.historyAt]
    if (last && last.path === here.path && last.line === here.line) return
    this.history = [...this.history.slice(0, this.historyAt + 1), here].slice(-HISTORY_MAX)
    this.historyAt = this.history.length - 1
  }

  back = (): void => this.travel(-1)

  forward = (): void => this.travel(1)

  private travel(step: number): void {
    this.recordPosition()
    const at = this.historyAt + step
    const target = this.history[at]
    if (!target) return
    this.historyAt = at
    void this.showPosition(target)
  }

  private async showPosition(target: Position): Promise<void> {
    const group = this.state.activeGroup
    const groups = this.state.groups.map((current, index) =>
      index === group
        ? {
            tabs: current.tabs.includes(target.path)
              ? current.tabs
              : [...current.tabs, target.path],
            active: target.path,
          }
        : current
    )
    this.set({ groups })
    const editor = await this.show(group, target.path)
    const position = { lineNumber: target.line, column: target.column }
    editor?.setPosition(position)
    editor?.revealPositionInCenterIfOutsideViewport(position)
    editor?.focus()
  }

  // —— files ——

  createFile = async (file: string): Promise<void> => {
    this.requireMount()
    await vscode.workspace.fs.writeFile(vscode.Uri.file(this.full(file)), new Uint8Array())
    await this.open(this.full(file))
  }

  // rename moves a file or a folder; open tabs follow it.
  rename = async (from: string, to: string): Promise<void> => {
    await this.flush()
    const moves = this.state.files
      .filter((file) => file === from || file.startsWith(`${from}/`))
      .map((file) => [file, to + file.slice(from.length)] as const)
    for (const [old, next] of moves) {
      this.requireMount()
      await vscode.workspace.fs.rename(
        vscode.Uri.file(this.full(old)),
        vscode.Uri.file(this.full(next)),
        { overwrite: false }
      )
    }
    const renamed = new Map(moves.map(([old, next]) => [this.full(old), this.full(next)]))
    const groups = this.state.groups.map((group) => ({
      tabs: group.tabs.map((tab) => renamed.get(tab) ?? tab),
      active: group.active ? (renamed.get(group.active) ?? group.active) : null,
    }))
    for (const old of renamed.keys()) {
      this.contentListeners.get(old)?.dispose()
      this.contentListeners.delete(old)
      this.refs.get(old)?.dispose()
      this.refs.delete(old)
    }
    this.set({ groups })
    groups.forEach((group, index) => {
      if (group.active) void this.show(index, group.active)
    })
  }

  // remove deletes a file or a folder and closes its tabs.
  remove = async (target: string): Promise<void> => {
    const gone = (path: string): boolean => {
      const file = this.relative(path)
      return file === target || file.startsWith(`${target}/`)
    }
    for (const [index, group] of this.state.groups.entries()) {
      for (const tab of group.tabs.filter(gone)) await this.close(index, tab)
    }
    this.requireMount()
    await vscode.workspace.fs.delete(vscode.Uri.file(this.full(target)), { recursive: true })
  }

  // discard puts a file back to the base version.
  discard = async (file: string): Promise<void> => {
    await this.flush()
    this.requireMount()
    await this.fs.discard(file)
    const ref = this.refs.get(this.full(file))
    const base = this.session.baseTexts[file]
    const model = this.modelOf(this.full(file))
    if (model && base !== undefined && model.getValue() !== base) {
      model.setValue(base)
      await ref?.object.save()
    }
  }

  // replaceAll replaces a query in every text file of the package; an
  // open file changes through its editor, so Ctrl+Z takes it back.
  replaceAll = async (
    query: string,
    replacement: string,
    options: FindOptions
  ): Promise<number> => {
    if (this.session.readonly) return 0
    let total = 0
    for (const [file, text] of Object.entries(this.texts())) {
      this.requireMount()
      const result = replaceIn(text, query, replacement, options)
      if (result.count === 0) continue
      total += result.count
      const path = this.full(file)
      const model = this.modelOf(path)
      if (model) {
        model.pushEditOperations(
          [],
          [{ range: model.getFullModelRange(), text: result.text }],
          () => null
        )
      } else {
        await vscode.workspace.fs.writeFile(
          vscode.Uri.file(path),
          new TextEncoder().encode(result.text)
        )
      }
    }
    await this.flush()
    return total
  }

  // newFileFolder is where a new file goes: beside the active file.
  newFileFolder = (): string => {
    const path = this.activePath()
    return path && this.isPackagePath(path) ? parentOf(this.relative(path)) : ''
  }

  // Snapshot on tab hide or navigation without waiting for Monaco's autosave.
  async saveDrafts(): Promise<void> {
    if (!this.live() || this.session.readonly) return
    const s = this.session
    const edits: [string, string][] = []
    for (const [path, ref] of this.refs) {
      if (!this.isWritable(path) || !ref.object.isDirty()) continue
      const file = this.relative(path),
        model = ref.object.textEditorModel
      if (model && Object.hasOwn(this.state.texts, file)) edits.push([file, model.getValue()])
    }
    await s.drafts.save(
      draftKey(s.subject, s.slug, s.owner, s.name, s.version),
      snapshotDrafts(s.baseTexts, this.state.drafts, edits)
    )
  }

  // —— problems ——

  // collectProblems lists what the editors mark, one problem per finding:
  // a finding that two collections carry (the language server's live one
  // and an explicit check's) is read once, by its place and code.
  private collectProblems(): void {
    const problems: Problem[] = []
    const seen = new Set<string>()
    for (const [uri, diagnostics] of vscode.languages.getDiagnostics()) {
      if (!this.isPackagePath(uri.path)) continue
      for (const diagnostic of diagnostics) {
        const code = typeof diagnostic.code === 'string' ? diagnostic.code : ''
        const place = `${uri.path}:${diagnostic.range.start.line}:${diagnostic.range.start.character}:${code}`
        if (seen.has(place)) continue
        seen.add(place)
        problems.push({
          path: uri.path,
          line: diagnostic.range.start.line + 1,
          column: diagnostic.range.start.character + 1,
          code,
          message: diagnostic.message,
          severity:
            diagnostic.severity === vscode.DiagnosticSeverity.Error
              ? 'error'
              : diagnostic.severity === vscode.DiagnosticSeverity.Warning
                ? 'warning'
                : 'info',
          source: diagnostic.source ?? '',
        })
      }
    }
    problems.sort((a, b) =>
      a.path === b.path ? a.line - b.line || a.column - b.column : a.path.localeCompare(b.path)
    )
    this.set({ problems })
  }

  // showResult puts a check's test failures into the problems; its other
  // findings are the language server's, live, and never land here twice.
  private showResult(result: CheckResult): void {
    if (!this.live()) return
    this.checks.clear()
    const byFile = new Map<string, vscode.Diagnostic[]>()
    for (const finding of result.diagnostics) {
      if (finding.code !== 'test_failed') continue
      const line = Math.max(finding.line - 1, 0)
      const column = Math.max(finding.col - 1, 0)
      const diagnostic = new vscode.Diagnostic(
        new vscode.Range(line, column, line, Number.MAX_SAFE_INTEGER),
        checkText(this.session.t, finding.code, finding.params, finding.message),
        finding.severity === 'warning'
          ? vscode.DiagnosticSeverity.Warning
          : vscode.DiagnosticSeverity.Error
      )
      diagnostic.source = this.session.t('packs.ide.problems.checkSource')
      diagnostic.code = finding.code
      byFile.set(finding.file, [...(byFile.get(finding.file) ?? []), diagnostic])
    }
    for (const [file, diagnostics] of byFile) {
      this.checks.set(vscode.Uri.file(this.full(file)), diagnostics)
    }
  }

  // check runs the publication checks; the answer counts the errors.
  check = async (): Promise<{ errors: number; warnings: number }> => {
    await this.flush()
    this.set({ checking: true })
    try {
      const result = await this.session.check(this.ownTexts(), false, [])
      this.showResult(result)
      this.set({ bottom: 'problems' })
      return {
        errors: result.diagnostics.filter((finding) => finding.severity !== 'warning').length,
        warnings: result.diagnostics.filter((finding) => finding.severity === 'warning').length,
      }
    } finally {
      this.set({ checking: false })
    }
  }

  // —— tests ——

  runTests = async (selection: string[]): Promise<void> => {
    if (this.state.run.status === 'running') return
    await this.flush()
    this.set({
      bottom: 'run',
      run: { status: 'running', selection, results: this.state.run.results, error: null },
    })
    try {
      const result = await this.session.check(this.ownTexts(), true, selection)
      this.showResult(result)
      const results: Record<string, TestCase> = {}
      for (const test of result.tests) results[testKey(test.file, test.name)] = test
      this.set({ run: { status: 'done', selection, results, error: null } })
    } catch (error) {
      this.set({
        run: {
          status: 'failed',
          selection,
          results: this.state.run.results,
          // The refusal in the UI's words: the server's reason when it is a
          // problem, a plain sentence otherwise — never the server's prose.
          error: isApiError(error) ? errorText(error) : this.session.t('packs.ide.run.failed'),
        },
      })
    }
    this.refreshGlyphs()
  }

  runAll = (): Promise<void> => this.runTests([])

  // runActiveFile runs the active test file's cases, or every case when
  // the active file is not a test file.
  runActiveFile = (): Promise<void> => {
    const path = this.activePath()
    const file = path && this.isPackagePath(path) ? this.relative(path) : ''
    return this.runTests(file.endsWith('_test.star') ? [file] : [])
  }

  rerunFailed = (): Promise<void> => {
    const failed = Object.entries(this.state.run.results)
      .filter(([, test]) => !test.ok)
      .map(([key]) => key)
    return this.runTests(failed)
  }

  // —— publishing ——

  changes = async (): Promise<ChangedPath[]> => {
    await this.flush()
    return changedPaths(this.session.baseTexts, this.texts())
  }

  // verify runs the checks and every test, as a publish will.
  verify = async (): Promise<CheckResult> => {
    await this.flush()
    const result = await this.session.check(this.ownTexts(), true, [])
    this.showResult(result)
    return result
  }

  publish = async (version: string): Promise<CheckResult | 'noManifest'> => {
    await this.flush()
    const texts = publishTexts(this.ownTexts(), version)
    if (!texts.ok) return 'noManifest'
    const payload = await publishFiles(this.session.originals, texts.texts)
    this.requireMount()
    const result = await this.session.publish(payload)
    this.showResult(result)
    return result
  }

  // runCommand runs an editor command (a keymap line run from the action
  // search) in the active editor.
  runCommand = (command: string): void => {
    const editor = this.activeEditor()
    editor?.focus()
    void vscode.commands.executeCommand(command)
  }

  // selection is the active editor's selected text, for a search to start
  // from.
  selection = (): string => {
    const editor = this.activeEditor()
    const range = editor?.getSelection()
    const text = range && !range.isEmpty() ? (editor?.getModel()?.getValueInRange(range) ?? '') : ''
    return text.includes('\n') ? '' : text
  }

  // —— the language server ——

  setServer = (server: LanguageServer | null, state: LspState): void => {
    this.server = server
    this.set({ lsp: state })
    for (const group of [0, 1]) this.refresh(group)
  }

  setClasses = (classes: Classes): void => {
    this.classes = classes
    this.refreshGlyphs()
    for (const group of [0, 1]) this.refresh(group)
  }

  // workspaceSymbols asks the server for the package's symbols by name.
  workspaceSymbols = async (
    query: string
  ): Promise<{ name: string; kind: number; path: string; line: number; column: number }[]> => {
    if (!this.server) return []
    const answer = await this.server.sendRequest<
      | {
          name: string
          kind: number
          location: { uri: string; range?: { start: { line: number; character: number } } }
        }[]
      | null
    >('workspace/symbol', { query })
    return (answer ?? []).map((symbol) => ({
      name: symbol.name,
      kind: symbol.kind,
      path: monaco.Uri.parse(symbol.location.uri).path,
      line: (symbol.location.range?.start.line ?? 0) + 1,
      column: (symbol.location.range?.start.character ?? 0) + 1,
    }))
  }

  private scheduleRefresh(group: number): void {
    clearTimeout(this.refreshTimers[group])
    this.refreshTimers[group] = setTimeout(() => this.refresh(group), REFRESH_MS)
  }

  // refresh asks the server what a group's file shows besides its text:
  // the outline (for the active group) and the locked lines.
  private refresh(group: number): void {
    const editor = this.editors[group]
    const model = editor?.getModel()
    this.refreshGlyphs()
    if (!editor || !model || model.getLanguageId() !== LANGUAGE_ID || !this.server) {
      if (editor) this.setZones(group, editor, [])
      if (group === this.state.activeGroup) this.set({ outline: [] })
      return
    }
    const uri = model.uri.toString()
    void this.server
      .sendRequest<LockedLine[] | null>(LOCKED_LINES, { uri })
      .then((lines) => {
        if (editor.getModel() === model) this.setZones(group, editor, lines ?? [])
      })
      .catch(() => this.setZones(group, editor, []))
    if (group !== this.state.activeGroup) return
    void this.server
      .sendRequest<Parameters<typeof outlineOf>[0]>('textDocument/documentSymbol', {
        textDocument: { uri },
      })
      .then((answer) => {
        if (editor.getModel() === model) this.set({ outline: outlineOf(answer) })
      })
      .catch(() => this.set({ outline: [] }))
  }

  // setZones draws the platform's locked lines as whole lines between the
  // source's: not text, never edited, the call's documentation on hover.
  private setZones(group: number, editor: monaco.editor.ICodeEditor, lines: LockedLine[]): void {
    const classes = this.classes
    editor.changeViewZones((accessor) => {
      for (const id of this.zones[group] ?? []) accessor.removeZone(id)
      this.zones[group] = []
      if (!classes) return
      lines.forEach((line, index) => {
        const node = document.createElement('div')
        node.className = classes.lockedZone
        node.textContent = line.Text
        node.title = line.Doc
        this.zones[group]?.push(
          accessor.addZone({
            afterLineNumber: Math.max(line.Line - 1, 0),
            heightInLines: 1,
            domNode: node,
            ordinal: index,
          })
        )
      })
    })
  }

  // refreshGlyphs puts a run icon beside each test, colored by its last
  // result.
  private refreshGlyphs(): void {
    const classes = this.classes
    if (!classes) return
    for (const [group, editor] of this.editors.entries()) {
      const path = editor?.getModel()?.uri.path
      const glyphs = this.glyphs[group]
      if (!editor || !path || !glyphs) continue
      const decorations = this.state.tests
        .filter((test) => this.full(test.file) === path)
        .map((test) => {
          const result = this.state.run.results[testKey(test.file, test.name)]
          return {
            range: new monaco.Range(test.line, 1, test.line, 1),
            options: {
              glyphMarginClassName: !result
                ? classes.runGlyph
                : result.ok
                  ? classes.passedGlyph
                  : classes.failedGlyph,
              glyphMarginHoverMessage: {
                value: this.session.t('packs.ide.run.runTest', { name: test.name }),
              },
            },
          }
        })
      glyphs.set(decorations)
    }
  }

  dispose(): void {
    if (this.disposed) return
    clearTimeout(this.draftTimer)
    void this.saveDrafts()
    this.disposed = true
    for (const listener of this.contentListeners.values()) listener.dispose()
    this.contentListeners.clear()
    for (const group of [0, 1]) this.detach(group)
    for (const timer of this.saves.values()) clearTimeout(timer)
    this.saves.clear()
    for (const ref of this.refs.values()) {
      // Drafts were captured before teardown. Release a dirty model without
      // sending a delayed file write into the next mounted package.
      if (this.session.mount.current() && ref.object.isDirty())
        void ref.object.revert({ soft: true })
      ref.dispose()
    }
    this.refs.clear()
    for (const disposable of this.disposables.splice(0).reverse()) disposable.dispose()
    this.listeners.clear()
  }
}
