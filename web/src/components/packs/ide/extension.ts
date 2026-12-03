// The stroppy-pack extension's code: what VS Code has nothing for — the
// run panel over the registry's check (a TestController: gutter icons,
// per-test results, rerun failed), the publish flow with its review and
// version picker, drafts and their discard, the read-only dependency tree,
// the language server's state and the cheat sheet.

import type { PublishFile } from '@api/queries/packs'
import { type DraftStore, draftKey } from '@lib/pack-drafts'
import * as vscode from 'vscode'
import { publishFiles } from '../fileCodec'
import { isOpenFor, type PackFileSystem } from './fs'
import { KEYMAP } from './keybindings'
import { COMMANDS, type Translate, VIEWS } from './manifest'
import { changedPaths, publishTexts, type VersionChoice, versionCandidates } from './publish'
import {
  type CheckResult,
  type DiscoveredTest,
  discoverTests,
  messageOf,
  outcomeOf,
  testKey,
} from './testing'

export interface DependencyInfo {
  owner: string
  name: string
  version: string
  files: string[]
}

// PackSession is what the page gives the extension: the package, the
// registry as verbs (check, publish, resolve), the drafts store and the
// page's own reactions (a published version navigates, a dropped language
// server reconnects).
export interface PackSession {
  // The signed-in user: the drafts are theirs alone.
  subject: string
  slug: string
  owner: string
  name: string
  version: string
  latest: string
  versions: readonly string[]
  readonly: boolean
  t: Translate
  // The registry's files of the base version, as the publish body takes them.
  originals: Record<string, PublishFile>
  baseTexts: Record<string, string>
  drafts: DraftStore
  dependencies: () => Promise<DependencyInfo[]>
  check: (files: Record<string, string>, runTests: boolean) => Promise<CheckResult>
  publish: (body: Record<string, PublishFile>, version: string) => Promise<CheckResult>
  onPublished: (version: string) => void
  reconnect: () => void
  reload: () => void
}

export type LspStatus = 'open' | 'closed'

export interface Activation {
  dispose: () => void
  setLspStatus: (status: LspStatus) => void
}

const VERSION = /^\d+\.\d+\.\d+(-rc\.\d+)?$/
const CONTROLLER = 'stroppy.packTests'

type DraftKind = 'modified' | 'added' | 'deleted'

function draftKind(base: Record<string, string>, path: string, text: string | null): DraftKind {
  if (text === null) return 'deleted'
  return base[path] === undefined ? 'added' : 'modified'
}

// activate registers everything of one session; a new package under the
// editor is a new activation after the previous one's disposal.
export async function activate(session: PackSession, fs: PackFileSystem): Promise<Activation> {
  const disposables: vscode.Disposable[] = []
  const add = <T extends vscode.Disposable>(disposable: T): T => {
    disposables.push(disposable)
    return disposable
  }

  const fileUri = (path: string): vscode.Uri => vscode.Uri.file(`${fs.root ?? ''}/${path}`)

  // assertOpen refuses a verb when the files under the editor are not the
  // session's: nothing goes to the registry for a package the user is no
  // longer looking at, and never through another tenant's session.
  const assertOpen = (): boolean => {
    if (isOpenFor(fs, session)) return true
    void vscode.window.showErrorMessage(session.t('packs.ide.wrongPackage'))
    return false
  }

  // Drafts reach the store as they happen.
  add(
    fs.onDraftChange(() => {
      void session.drafts.save(
        draftKey(session.subject, session.slug, session.owner, session.name, session.version),
        fs.drafts()
      )
    })
  )

  // Status bar: the package, and the language server's state.
  const packageItem = add(vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 200))
  packageItem.text = `${session.owner}/${session.name}@${session.version}`
  packageItem.tooltip = session.t('packs.ide.status.package')
  packageItem.command = COMMANDS.cheatSheet
  packageItem.show()

  const lspItem = add(vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 201))
  const setLspStatus = (status: LspStatus): void => {
    lspItem.text =
      status === 'open' ? session.t('packs.ide.lsp.open') : session.t('packs.ide.lsp.closed')
    lspItem.tooltip =
      status === 'open'
        ? session.t('packs.ide.lsp.openHint')
        : session.t('packs.ide.lsp.closedHint')
    lspItem.command = status === 'open' ? COMMANDS.check : COMMANDS.reconnect
    lspItem.backgroundColor =
      status === 'open' ? undefined : new vscode.ThemeColor('statusBarItem.warningBackground')
    lspItem.show()
  }
  setLspStatus('closed')

  // The dependency tree: read-only packages of the closure, their files
  // opened on click.
  const dependencyEmitter = add(new vscode.EventEmitter<void>())
  let dependencies: DependencyInfo[] = []
  add(
    vscode.window.createTreeView(VIEWS.dependencies, {
      showCollapseAll: true,
      treeDataProvider: {
        onDidChangeTreeData: dependencyEmitter.event,
        getChildren: (element: vscode.TreeItem | undefined): vscode.TreeItem[] => {
          if (element === undefined) return dependencies.map(toDependencyItem)
          const dependency = dependencies.find(
            (candidate) => dependencyUri(candidate).toString() === element.resourceUri?.toString()
          )
          if (!dependency) return []
          return dependency.files.map((file) => dependencyFileItem(dependencyUri(dependency), file))
        },
        getTreeItem: (element: vscode.TreeItem): vscode.TreeItem => element,
      },
    })
  )
  const refreshDependencies = async (): Promise<void> => {
    dependencies = await session.dependencies()
    dependencyEmitter.fire()
  }
  add(
    vscode.commands.registerCommand(COMMANDS.refreshDependencies, () => void refreshDependencies())
  )
  void refreshDependencies()

  // Drafts view: every file that differs from the base, with its discard.
  const draftEmitter = add(new vscode.EventEmitter<void>())
  add(fs.onDraftChange(() => draftEmitter.fire()))
  const draftsTree = add(
    vscode.window.createTreeView(VIEWS.drafts, {
      treeDataProvider: {
        onDidChangeTreeData: draftEmitter.event,
        getChildren: (): vscode.TreeItem[] =>
          Object.entries(fs.drafts()).map(([path, text]) => {
            const kind = draftKind(session.baseTexts, path, text)
            const item = new vscode.TreeItem(path, vscode.TreeItemCollapsibleState.None)
            item.id = path
            item.description = session.t(`packs.ide.drafts.${kind}`)
            item.tooltip = session.t('packs.ide.drafts.discard')
            item.contextValue = 'draft'
            if (text !== null)
              item.command = { command: 'vscode.open', title: 'Open', arguments: [fileUri(path)] }
            return item
          }),
        getTreeItem: (element: vscode.TreeItem): vscode.TreeItem => element,
      },
    })
  )
  draftsTree.message = session.t('packs.ide.drafts.hint')
  const discard = async (item?: vscode.TreeItem | undefined): Promise<void> => {
    const paths = item?.id ? [item.id] : Object.keys(fs.drafts())
    for (const path of paths) await fs.discard(path)
    await session.drafts.save(
      draftKey(session.subject, session.slug, session.owner, session.name, session.version),
      fs.drafts()
    )
    void vscode.window.showInformationMessage(
      paths.length === 1
        ? session.t('packs.ide.drafts.discarded')
        : session.t('packs.ide.drafts.discardedAll')
    )
  }
  add(vscode.commands.registerCommand(COMMANDS.discard, discard))
  add(vscode.commands.registerCommand(COMMANDS.discardAll, () => void discard()))

  // Draft badges in the explorer: modified, added.
  add(
    vscode.window.registerFileDecorationProvider({
      provideFileDecoration: (uri): vscode.FileDecoration | undefined => {
        const path = relativePath(fs.root, uri.path)
        if (path === null) return undefined
        const text = fs.drafts()[path]
        if (text === undefined) return undefined
        const kind = draftKind(session.baseTexts, path, text)
        return new vscode.FileDecoration(
          kind === 'added' ? 'U' : 'M',
          session.t(`packs.ide.drafts.${kind}`),
          new vscode.ThemeColor(
            kind === 'added'
              ? 'gitDecoration.untrackedForeground'
              : 'gitDecoration.modifiedForeground'
          )
        )
      },
    })
  )

  // Check and publish results as diagnostics: the Problems panel and the
  // editor's squiggles.
  const diagnostics = add(vscode.languages.createDiagnosticCollection('stroppy.pack'))
  const showDiagnostics = (result: CheckResult): void => {
    diagnostics.clear()
    for (const finding of result.diagnostics) {
      const uri = fileUri(finding.file)
      const line = Math.max(finding.line - 1, 0)
      const column = Math.max(finding.col - 1, 0)
      const diagnostic = new vscode.Diagnostic(
        new vscode.Range(line, column, line, Number.MAX_SAFE_INTEGER),
        `${finding.code}: ${finding.message}`,
        finding.severity === 'warning'
          ? vscode.DiagnosticSeverity.Warning
          : vscode.DiagnosticSeverity.Error
      )
      diagnostic.source = 'stroppy.pack'
      diagnostic.code = finding.code
      diagnostics.set(uri, [...(diagnostics.get(uri) ?? []), diagnostic])
    }
  }
  add(
    vscode.commands.registerCommand(COMMANDS.check, async (): Promise<void> => {
      if (!assertOpen()) return
      const result = await session.check(fs.textFiles(), false)
      showDiagnostics(result)
      const errors = result.diagnostics.filter((finding) => finding.severity === 'error').length
      void vscode.window.showInformationMessage(
        errors === 0
          ? session.t('packs.ide.check.ok')
          : session.t('packs.ide.check.problems', { count: errors })
      )
    })
  )

  // The run panel: a test controller over the registry's check with the
  // tests on. Items follow the files; a run is one check of the whole
  // package, its per-test results marked on the items.
  const controller = add(
    vscode.tests.createTestController(CONTROLLER, session.t('packs.ide.tests.title'))
  )
  const items = new Map<string, vscode.TestItem>()
  const syncItems = (): void => {
    const next = discoverTests(fs.textFiles())
    const keep = new Set<string>()
    for (const test of next) {
      const key = testKey(test.file, test.name)
      keep.add(key)
      const existing = items.get(key)
      if (existing) {
        existing.range = rangeOf(test)
        continue
      }
      const item = controller.createTestItem(key, test.name, fileUri(test.file))
      item.range = rangeOf(test)
      controller.items.add(item)
      items.set(key, item)
    }
    for (const [key, item] of items) {
      if (!keep.has(key)) {
        controller.items.delete(item.id)
        items.delete(key)
      }
    }
  }
  add(fs.onDraftChange(syncItems))
  syncItems()
  const runProfile = add(
    controller.createRunProfile(
      session.t('packs.ide.tests.run'),
      vscode.TestRunProfileKind.Run,
      async (request) => {
        if (!assertOpen()) return
        syncItems()
        const run = controller.createTestRun(request)
        const requested = new Set<string>()
        for (const item of request.include ?? [...items.values()]) requested.add(item.id)
        for (const key of requested) {
          const item = items.get(key)
          if (item) run.enqueued(item)
        }
        try {
          const result = await session.check(fs.textFiles(), true)
          showDiagnostics(result)
          for (const test of result.tests) {
            const key = testKey(test.file, test.name)
            const item = items.get(key)
            if (!item || !requested.has(key)) continue
            if (outcomeOf(test) === 'passed') run.passed(item)
            else run.failed(item, [new vscode.TestMessage(messageOf(test))])
          }
          for (const key of requested) {
            const item = items.get(key)
            if (item && !result.tests.some((test) => testKey(test.file, test.name) === key)) {
              run.errored(item, [new vscode.TestMessage(session.t('packs.ide.tests.notRun'))])
            }
          }
        } catch (error) {
          for (const item of items.values()) {
            if (requested.has(item.id)) {
              run.errored(item, [
                new vscode.TestMessage(error instanceof Error ? error.message : String(error)),
              ])
            }
          }
        } finally {
          run.end()
        }
      },
      true
    )
  )
  add(vscode.commands.registerCommand(COMMANDS.runTests, () => void runTestsOf(undefined)))
  add(
    vscode.commands.registerCommand(COMMANDS.runFile, async (): Promise<void> => {
      const document = vscode.window.activeTextEditor?.document
      if (document) await runTestsOf(document.uri.path)
    })
  )
  async function runTestsOf(path: string | undefined): Promise<void> {
    const include =
      path === undefined
        ? [...items.values()]
        : [...items.values()].filter((item) => item.uri?.path === path)
    await vscode.commands.executeCommand('vscode.runTests', { tests: include, profile: runProfile })
  }

  // The publish flow: pick a version, review the changes against the base
  // in the multi-diff editor, confirm, publish; the page then navigates to
  // the published version.
  const review = async (changes: ReturnType<typeof changedPaths>): Promise<void> => {
    const pairs = changes
      .filter((change) => change.kind !== 'deleted')
      .map((change) => ({
        original: vscode.Uri.file(`${baseRoot(fs)}/${change.path}`),
        modified: fileUri(change.path),
      }))
    if (pairs.length > 0) {
      await vscode.commands.executeCommand(
        'vscode.changes',
        session.t('packs.ide.publish.reviewTitle'),
        pairs
      )
    }
  }
  add(
    vscode.commands.registerCommand(COMMANDS.review, async (): Promise<void> => {
      await review(changedPaths(session.baseTexts, fs.textFiles()))
    })
  )
  add(
    vscode.commands.registerCommand(COMMANDS.publish, async (): Promise<void> => {
      if (!assertOpen()) return
      if (session.readonly) {
        void vscode.window.showWarningMessage(session.t('packs.ide.publish.readonly'))
        return
      }
      const working = fs.textFiles()
      const changes = changedPaths(session.baseTexts, working)
      if (changes.length === 0) {
        void vscode.window.showInformationMessage(session.t('packs.ide.publish.nothing'))
        return
      }
      const version = await pickVersion(session)
      if (version === undefined) return
      await review(changes)
      const choice = await vscode.window.showWarningMessage(
        session.t('packs.ide.publish.confirm', { version, count: changes.length }),
        { modal: true },
        session.t('packs.ide.publish.action')
      )
      if (choice !== session.t('packs.ide.publish.action')) return
      const texts = publishTexts(working, version)
      if (!texts.ok) {
        void vscode.window.showErrorMessage(session.t('packs.ide.publish.noManifest'))
        return
      }
      try {
        const result = await session.publish(
          await publishFiles(session.originals, texts.texts),
          version
        )
        showDiagnostics(result)
        if (!result.ok) {
          void vscode.window.showErrorMessage(
            session.t('packs.ide.publish.refused', { count: result.diagnostics.length })
          )
          return
        }
        void vscode.window.showInformationMessage(session.t('packs.ide.publish.done', { version }))
        session.onPublished(version)
      } catch (error) {
        void vscode.window.showErrorMessage(
          session.t('packs.ide.publish.failed', {
            error: error instanceof Error ? error.message : String(error),
          })
        )
      }
    })
  )

  add(vscode.commands.registerCommand(COMMANDS.reconnect, () => session.reconnect()))
  add(
    vscode.commands.registerCommand(COMMANDS.cheatSheet, async (): Promise<void> => {
      const pick = await vscode.window.showQuickPick(
        KEYMAP.map((shortcut) => ({
          label: shortcut.keys,
          description: session.t(`packs.ide.keys.${shortcut.id}`),
          detail: session.t(`packs.ide.keys.categories.${shortcut.category}`),
          command: shortcut.command,
        })),
        {
          title: session.t('packs.ide.cheatSheet.title'),
          placeHolder: session.t('packs.ide.cheatSheet.hint'),
        }
      )
      if (pick) await vscode.commands.executeCommand(pick.command)
    })
  )

  return {
    setLspStatus,
    dispose: () => {
      for (const disposable of disposables.splice(0).reverse()) disposable.dispose()
    },
  }
}

// pickVersion asks the version to publish as: the next rc first, then the
// existing rc versions, or a typed one.
async function pickVersion(session: PackSession): Promise<string | undefined> {
  const candidates = versionCandidates(session.latest, session.versions)
  const custom: vscode.QuickPickItem & { pick: 'custom' } = {
    pick: 'custom',
    label: session.t('packs.ide.publish.custom'),
    description: session.t('packs.ide.publish.customHint'),
  }
  const choice = await vscode.window.showQuickPick<
    vscode.QuickPickItem & { pick?: VersionChoice['kind']; version?: string }
  >(
    [
      ...candidates.map(
        (candidate): vscode.QuickPickItem & { pick: VersionChoice['kind']; version: string } => ({
          pick: candidate.kind,
          version: candidate.version,
          label: candidate.version,
          description: session.t(`packs.ide.publish.kinds.${candidate.kind}`),
        })
      ),
      custom,
    ],
    { title: session.t('packs.ide.publish.pickTitle') }
  )
  if (!choice) return undefined
  if (choice.pick !== 'custom' && 'version' in choice) return choice.version
  const typed = await vscode.window.showInputBox({
    prompt: session.t('packs.ide.publish.customPrompt'),
    placeHolder: session.t('packs.ide.publish.customPlaceHolder'),
    validateInput: (value) =>
      VERSION.test(value) ? undefined : session.t('packs.ide.publish.invalidVersion'),
  })
  return typed === undefined ? undefined : typed
}

function rangeOf(test: DiscoveredTest): vscode.Range {
  return new vscode.Range(test.line - 1, 0, test.line - 1, 0)
}

// baseRoot is the folder the provider serves the base version's files
// under, read-only: the original side of a review's diff.
function baseRoot(fs: PackFileSystem): string {
  return `${fs.root}.base`
}

function relativePath(root: string | null, path: string): string | null {
  return root !== null && path.startsWith(`${root}/`) ? path.slice(root.length + 1) : null
}

function dependencyUri(dependency: DependencyInfo): vscode.Uri {
  return vscode.Uri.file(`/packs/${dependency.owner}/${dependency.name}@v0/${dependency.version}`)
}

function toDependencyItem(dependency: DependencyInfo): vscode.TreeItem {
  const item = new vscode.TreeItem(
    `${dependency.owner}/${dependency.name}`,
    vscode.TreeItemCollapsibleState.Collapsed
  )
  item.id = dependencyUri(dependency).path
  item.resourceUri = dependencyUri(dependency)
  item.description = `@${dependency.version}`
  item.tooltip = `${dependency.owner}/${dependency.name}@${dependency.version} — ${dependency.files.length}`
  item.contextValue = 'dependency'
  return item
}

function dependencyFileItem(root: vscode.Uri, file: string): vscode.TreeItem {
  const uri = vscode.Uri.joinPath(root, file)
  const item = new vscode.TreeItem(file, vscode.TreeItemCollapsibleState.None)
  item.resourceUri = uri
  item.tooltip = file
  item.command = { command: 'vscode.open', title: 'Open', arguments: [uri] }
  return item
}
