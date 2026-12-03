// The workbench: VS Code's own editor host (monaco-vscode-api) rendered in
// a shadow root of the application page, its services the real ones
// (explorer, editor groups, search, problems, outline, quick access,
// keybindings, bulk edit, testing), the package's files as its file system
// and the language server over the door. Initialized once per application.

// The browser runtime abstraction layers first: the language client's
// modules evaluate against them, and a module that runs before its layer
// is installed throws "No runtime abstraction layer installed".
import 'vscode-jsonrpc/browser'
import 'vscode-languageclient/browser'
import { type IWorkbenchConstructionOptions, LogLevel } from '@codingame/monaco-vscode-api'
import type {
  RegisterExtensionResult,
  RegisterLocalProcessExtensionResult,
} from '@codingame/monaco-vscode-api/extensions'
import getBulkEditServiceOverride from '@codingame/monaco-vscode-bulk-edit-service-override'
import getDialogsServiceOverride from '@codingame/monaco-vscode-dialogs-service-override'
import getExplorerServiceOverride from '@codingame/monaco-vscode-explorer-service-override'
import {
  type IFileWriteOptions,
  InMemoryFileSystemProvider,
  registerFileSystemOverlay,
} from '@codingame/monaco-vscode-files-service-override'
import type { GrafanaTheme2 } from '@grafana/data'
import '@codingame/monaco-vscode-json-default-extension'
import getKeybindingsServiceOverride from '@codingame/monaco-vscode-keybindings-service-override'
import getLifecycleServiceOverride from '@codingame/monaco-vscode-lifecycle-service-override'
import getLocalizationServiceOverride from '@codingame/monaco-vscode-localization-service-override'
import getMarkersServiceOverride from '@codingame/monaco-vscode-markers-service-override'
import getNotificationsServiceOverride from '@codingame/monaco-vscode-notifications-service-override'
import getOutlineServiceOverride from '@codingame/monaco-vscode-outline-service-override'
import '@codingame/monaco-vscode-search-result-default-extension'
import getSearchServiceOverride from '@codingame/monaco-vscode-search-service-override'
import getSnippetsServiceOverride from '@codingame/monaco-vscode-snippets-service-override'
import getStorageServiceOverride from '@codingame/monaco-vscode-storage-service-override'
import getTestingServiceOverride from '@codingame/monaco-vscode-testing-service-override'
import '@codingame/monaco-vscode-theme-defaults-default-extension'
import getBannerServiceOverride from '@codingame/monaco-vscode-view-banner-service-override'
import getStatusBarServiceOverride from '@codingame/monaco-vscode-view-status-bar-service-override'
import getTitleBarServiceOverride from '@codingame/monaco-vscode-view-title-bar-service-override'
import {
  attachPart,
  getSideBarPosition,
  isPartVisibile,
  onDidChangeSideBarPosition,
  onPartVisibilityChange,
  Parts,
  Position,
} from '@codingame/monaco-vscode-views-service-override'
import {
  createDefaultLocaleConfiguration,
  initLocaleLoader,
} from 'monaco-languageclient/vscodeApiLocales'
import {
  defaultHtmlAugmentationInstructions,
  type MonacoVscodeApiConfig,
  MonacoVscodeApiWrapper,
} from 'monaco-languageclient/vscodeApiWrapper'
import { configureDefaultWorkerFactory } from 'monaco-languageclient/workerFactory'
import * as vscode from 'vscode'
import 'vscode/localExtensionHost'
import { type DependencyLoader, type OpenedPackage, PackFileSystem, workspaceContent } from './fs'
import layout from './layout.css?inline'
import {
  EXTENSION_ID,
  GRAMMAR_FILE,
  LANGUAGE_CONFIGURATION_FILE,
  languageConfiguration,
  manifest,
  type Translate,
} from './manifest'
import grammar from './starlark.tmLanguage.json?raw'
import { userConfiguration } from './theme'

export interface WorkbenchDeps {
  // The application's language: the workbench's own strings follow it.
  locale: string
  theme: GrafanaTheme2
  t: Translate
  // The page's shadow root the workbench is mounted in: the container is
  // appended to it before the services start, because the api injects VS
  // Code's styles into the root its container is in at that moment — a
  // detached container puts them into the document, outside the shadow
  // root, and the workbench lays out unstyled.
  root: ShadowRoot
}

export interface Workbench {
  // The workbench's DOM, already inside the page's shadow root.
  readonly container: HTMLElement
  readonly fs: PackFileSystem
  readonly vscode: typeof vscode
  // openPackage binds a session: the package under the editor and its own
  // dependency loader (the loader carries the tenant and the credentials).
  // The previous session's editors close; nothing of it stays readable.
  openPackage: (pkg: OpenedPackage, loadDependency: DependencyLoader) => Promise<void>
}

// The workspace file lives in VS Code's user-data file system — writable,
// in memory — never in the package's file system: the workbench saves it
// whenever the folders change.
// The workspace file lives in its own in-memory provider — writable, never
// the package's file system: the workbench saves it whenever the folders
// change. The provider is registered as an overlay before the services start.
const WORKSPACE = vscode.Uri.file('/stroppy.code-workspace')
const workspaceFiles = new InMemoryFileSystemProvider()
const WORKSPACE_WRITE: IFileWriteOptions = {
  create: true,
  overwrite: true,
  unlock: false,
  atomic: false,
}
const utf8 = new TextEncoder()

async function writeWorkspace(pkg: { root: string; owner: string; name: string }): Promise<void> {
  await workspaceFiles.writeFile(WORKSPACE, utf8.encode(workspaceContent(pkg)), WORKSPACE_WRITE)
}

let starting: Promise<Workbench> | null = null

// workbench starts the one workbench of the application — VS Code's
// services initialize once — and every later call returns the same
// promise; what is bound to a session (the package, the loader, the
// language server, the token) comes through openPackage on every mount.
export function workbench(deps: WorkbenchDeps): Promise<Workbench> {
  starting ??= start(deps)
  return starting
}

// isLocalProcess tells the extension registered to run in the page (the
// one whose API the editor code imports as `vscode`).
function isLocalProcess(
  result: RegisterExtensionResult | undefined
): result is RegisterLocalProcessExtensionResult {
  return result !== undefined && 'getApi' in result && 'setAsDefaultApi' in result
}

async function start(deps: WorkbenchDeps): Promise<Workbench> {
  await initLocaleLoader(deps.locale)

  const fs = new PackFileSystem()
  registerFileSystemOverlay(2, workspaceFiles)
  registerFileSystemOverlay(1, fs)

  // The container fills the page's host (position: relative): an absolute
  // box does not depend on the page's height chain, a percentage would.
  const container = document.createElement('div')
  Object.assign(container.style, {
    position: 'absolute',
    inset: '0',
    display: 'flex',
    flexDirection: 'column',
  })
  // The layout of the markup the api augments the container with: the
  // boxes are ours, the parts inside them are the api's.
  const style = document.createElement('style')
  style.textContent = layout
  deps.root.append(style)
  // Mounted before the services start: the styles go where the container is.
  deps.root.append(container)

  const workspaceConfig: IWorkbenchConstructionOptions = {
    workspaceProvider: {
      trusted: true,
      workspace: { workspaceUri: WORKSPACE },
      open: async () => true,
    },
    configurationDefaults: {
      // VS Code's title variables, joined so no literal looks like a template.
      'window.title': [
        '$',
        '{dirty}',
        '$',
        '{activeEditorShort}',
        '$',
        '{separator}',
        '$',
        '{rootName}',
      ].join(''),
    },
  }

  const config: MonacoVscodeApiConfig = {
    $type: 'extended',
    logLevel: LogLevel.Warning,
    viewsConfig: {
      $type: 'ViewsService',
      htmlContainer: container,
      htmlAugmentationInstructions: defaultHtmlAugmentationInstructions,
      viewsInitFunc: () => viewsInit(container),
    },
    serviceOverrides: {
      ...getKeybindingsServiceOverride(),
      ...getLifecycleServiceOverride(),
      ...getLocalizationServiceOverride(createDefaultLocaleConfiguration()),
      ...getBannerServiceOverride(),
      ...getStatusBarServiceOverride(),
      ...getTitleBarServiceOverride(),
      ...getExplorerServiceOverride(),
      ...getSearchServiceOverride(),
      ...getMarkersServiceOverride(),
      // tokenizers run under VS Code's tokenization (the standalone call
      // alone expects a standalone theme the workbench never sets).
      ...getOutlineServiceOverride(),
      ...getStorageServiceOverride(),
      ...getNotificationsServiceOverride(),
      ...getDialogsServiceOverride(),
      ...getSnippetsServiceOverride(),
      ...getTestingServiceOverride(),
      ...getBulkEditServiceOverride(),
    },
    workspaceConfig,
    userConfiguration: { json: userConfiguration(deps.theme) },
    extensions: [
      {
        config: manifest(deps.t),
        filesOrContents: new Map([
          [LANGUAGE_CONFIGURATION_FILE, languageConfiguration()],
          [GRAMMAR_FILE, grammar],
        ]),
      },
    ],
    monacoWorkerFactory: configureDefaultWorkerFactory,
  }

  // The workbench reads the workspace at start: an empty multi-root
  // workspace, the package's folder joins on the first openPackage.
  await workspaceFiles.writeFile(
    WORKSPACE,
    utf8.encode(JSON.stringify({ folders: [] })),
    WORKSPACE_WRITE
  )

  const api = new MonacoVscodeApiWrapper(config)
  await api.start()

  // The secondary side bar opens by default with nothing in it: no view is
  // contributed there, and its box takes the editors' width. Closed once;
  // the user opens it like any other.
  if (isPartVisibile(Parts.AUXILIARYBAR_PART)) {
    await vscode.commands.executeCommand('workbench.action.toggleAuxiliaryBar')
  }

  const registered = api.getExtensionRegisterResult(EXTENSION_ID)
  if (!isLocalProcess(registered)) {
    throw new Error(`the ${EXTENSION_ID} extension was not registered`)
  }
  await registered.setAsDefaultApi()

  return {
    container,
    fs,
    vscode,
    openPackage: async (pkg, loadDependency) => {
      // The old session's editors go first: their models are released
      // with them, and nothing of the old package stays open.
      await vscode.commands.executeCommand('workbench.action.closeAllEditors')
      fs.openPackage(pkg, loadDependency)
      await writeWorkspace(pkg)
      const count = vscode.workspace.workspaceFolders?.length ?? 0
      await vscode.workspace.updateWorkspaceFolders(0, count, {
        uri: vscode.Uri.file(pkg.root),
        name: `${pkg.owner}/${pkg.name}`,
      })
    },
  }
}

// viewsInit attaches VS Code's parts to the workbench's elements. The
// library's own init queries the document; the workbench lives in a shadow
// root, so every element is looked up in the container.
async function viewsInit(container: HTMLElement): Promise<void> {
  const element = (selector: string): HTMLElement | null =>
    container.querySelector<HTMLElement>(selector)
  const side = (left: string, right: string): string =>
    getSideBarPosition() === Position.LEFT ? left : right

  const parts = [
    { part: Parts.TITLEBAR_PART, selector: () => '#titleBar' },
    { part: Parts.BANNER_PART, selector: () => '#banner' },
    {
      part: Parts.SIDEBAR_PART,
      selector: () => side('#sidebar', '#sidebar-right'),
      onDidElementChange: onDidChangeSideBarPosition,
    },
    {
      part: Parts.ACTIVITYBAR_PART,
      selector: () => side('#activityBar', '#activityBar-right'),
      onDidElementChange: onDidChangeSideBarPosition,
    },
    {
      part: Parts.AUXILIARYBAR_PART,
      selector: () => side('#auxiliaryBar', '#auxiliaryBar-left'),
      onDidElementChange: onDidChangeSideBarPosition,
    },
    { part: Parts.EDITOR_PART, selector: () => '#editors' },
    { part: Parts.PANEL_PART, selector: () => '#panel' },
    { part: Parts.STATUSBAR_PART, selector: () => '#statusBar' },
  ]

  for (const config of parts) {
    const first = element(config.selector())
    if (first) attachPart(config.part, first)
    config.onDidElementChange?.(() => {
      const next = element(config.selector())
      if (next) attachPart(config.part, next)
    })
    const current = element(config.selector())
    if (current && !isPartVisibile(config.part)) current.style.display = 'none'
    onPartVisibilityChange(config.part, (visible) => {
      const target = element(config.selector())
      if (target) target.style.display = visible ? 'block' : 'none'
    })
  }
}
