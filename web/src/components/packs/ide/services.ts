// The editor's services: VS Code's own (TextMate highlighting, themes,
// keybindings, files, models, bulk edits, the language client's API) with
// no part of VS Code's interface — the shell around the editors is the
// page's own (PackIde). The services start once per application; a mount
// binds its package through the file system and the opener.

// The browser runtime abstraction layers first: the language client's
// modules evaluate against them, and a module that runs before its layer
// is installed throws "No runtime abstraction layer installed".
import 'vscode-jsonrpc/browser'
import 'vscode-languageclient/browser'
import { LogLevel } from '@codingame/monaco-vscode-api'
import type {
  RegisterExtensionResult,
  RegisterLocalProcessExtensionResult,
} from '@codingame/monaco-vscode-api/extensions'
import getBulkEditServiceOverride from '@codingame/monaco-vscode-bulk-edit-service-override'
import { updateUserConfiguration } from '@codingame/monaco-vscode-configuration-service-override'
import type { IEditorOptions } from '@codingame/monaco-vscode-editor-service-override'
import { registerFileSystemOverlay } from '@codingame/monaco-vscode-files-service-override'
import '@codingame/monaco-vscode-json-default-extension'
import getKeybindingsServiceOverride from '@codingame/monaco-vscode-keybindings-service-override'
import getLocalizationServiceOverride from '@codingame/monaco-vscode-localization-service-override'
import '@codingame/monaco-vscode-theme-defaults-default-extension'
import {
  createDefaultLocaleConfiguration,
  initLocaleLoader,
} from 'monaco-languageclient/vscodeApiLocales'
import {
  type MonacoVscodeApiConfig,
  MonacoVscodeApiWrapper,
} from 'monaco-languageclient/vscodeApiWrapper'
import { useWorkerFactory, Worker } from 'monaco-languageclient/workerFactory'
import type { Mode } from '@/kit/tokens'
import { PackFileSystem } from './fs'
import {
  EXTENSION_ID,
  GRAMMAR_FILE,
  LANGUAGE_CONFIGURATION_FILE,
  languageConfiguration,
  manifest,
} from './manifest'
import grammar from './starlark.tmLanguage.json?raw'
import { themeSettings } from './theme'

// Opener is where a jump lands (go to declaration, a peek's "open", a
// reference): the shell opens the path in a tab, at the 1-based place when
// given; sideBySide asks for the other group. The shell places the cursor
// itself, so the services get no editor back and drop their reference.
export type Opener = (path: string, at: Place | undefined, sideBySide: boolean) => Promise<void>

export interface Place {
  line: number
  column: number
}

// placeOf reads the selection a jump asks for: the services pass VS Code's
// text editor options under the editor options' type.
export function placeOf(options: IEditorOptions | undefined): Place | undefined {
  if (!options || !('selection' in options)) return undefined
  const selection = options.selection
  if (typeof selection !== 'object' || selection === null) return undefined
  if (!('startLineNumber' in selection) || typeof selection.startLineNumber !== 'number')
    return undefined
  const column =
    'startColumn' in selection && typeof selection.startColumn === 'number'
      ? selection.startColumn
      : 1
  return { line: selection.startLineNumber, column }
}

export interface Services {
  readonly fs: PackFileSystem
  // setOpener binds the mounted shell; null unbinds it (a jump then opens
  // nothing).
  setOpener: (opener: Opener | null) => void
  // setMode applies the kit's colors of a theme mode.
  setMode: (mode: Mode) => Promise<void>
  // activateStyles puts VS Code's styles into the page while the editor is
  // mounted; the returned function takes them out again. The other Monaco
  // of the application (Grafana's CodeEditor, another version) styles the
  // same class names: the two never share a screen, and never a stylesheet.
  activateStyles: () => () => void
}

export interface ServicesDeps {
  // The application's language: the editor's own strings follow it.
  locale: string
  mode: Mode
}

// The started services live on the page, not in this module: a module
// evaluated twice (a dev re-import after an update) finds them and reuses
// them, and the API is initialized once — without the warning a second
// start prints.
const PAGE_KEY = '__stroppyPackIdeServices'

function pageServices(): Promise<Services> | undefined {
  return Reflect.get(globalThis, PAGE_KEY)
}

// services starts the services once; every later call gets the same ones.
export function services(deps: ServicesDeps): Promise<Services> {
  const started = pageServices()
  if (started) return started
  const starting = start(deps)
  Reflect.set(globalThis, PAGE_KEY, starting)
  return starting
}

// isLocalProcess tells the extension registered to run in the page (the
// one whose API the editor code imports as `vscode`).
function isLocalProcess(
  result: RegisterExtensionResult | undefined
): result is RegisterLocalProcessExtensionResult {
  return result !== undefined && 'getApi' in result && 'setAsDefaultApi' in result
}

async function start(deps: ServicesDeps): Promise<Services> {
  await initLocaleLoader(deps.locale)

  const fs = new PackFileSystem()
  registerFileSystemOverlay(1, fs)

  let opener: Opener | null = null
  const before = new Set(document.adoptedStyleSheets)

  const config: MonacoVscodeApiConfig = {
    $type: 'extended',
    logLevel: LogLevel.Warning,
    viewsConfig: {
      $type: 'EditorService',
      openEditorFunc: async (model, options, sideBySide) => {
        await opener?.(model.object.textEditorModel.uri.path, placeOf(options), sideBySide === true)
        return undefined
      },
    },
    serviceOverrides: {
      ...getKeybindingsServiceOverride(),
      ...getLocalizationServiceOverride(createDefaultLocaleConfiguration()),
      ...getBulkEditServiceOverride(),
    },
    workspaceConfig: {
      workspaceProvider: {
        trusted: true,
        workspace: { folderUri: fs.workspace },
        open: async () => true,
      },
    },
    userConfiguration: { json: JSON.stringify(themeSettings(deps.mode)) },
    extensions: [
      {
        config: manifest(),
        filesOrContents: new Map([
          [LANGUAGE_CONFIGURATION_FILE, languageConfiguration()],
          [GRAMMAR_FILE, grammar],
        ]),
      },
    ],
    // The workers are Monaco's editor, the extension host and TextMate's
    // tokenizer, and their loaders are declared here rather than taken from
    // the client's default factory: Vite resolves `new URL('<module>',
    // import.meta.url)` in the application's own modules only; the factory
    // names bare module paths, which in dev resolve to nothing, and the
    // workers never load (the editor then runs on the main thread).
    monacoWorkerFactory: (logger) =>
      useWorkerFactory({
        logger,
        workerLoaders: {
          editorWorkerService: () =>
            new Worker(
              new URL(
                '@codingame/monaco-vscode-editor-api/esm/vs/editor/editor.worker.js',
                import.meta.url
              ),
              { type: 'module' }
            ),
          extensionHostWorkerMain: () =>
            new Worker(
              new URL('@codingame/monaco-vscode-api/workers/extensionHost.worker', import.meta.url),
              { type: 'module' }
            ),
          TextMateWorker: () =>
            new Worker(
              new URL('@codingame/monaco-vscode-textmate-service-override/worker', import.meta.url),
              { type: 'module' }
            ),
        },
      }),
  }

  const api = new MonacoVscodeApiWrapper(config)
  await api.start()

  const registered = api.getExtensionRegisterResult(EXTENSION_ID)
  if (!isLocalProcess(registered)) {
    throw new Error(`the ${EXTENSION_ID} extension was not registered`)
  }
  await registered.setAsDefaultApi()

  // The services adopted their stylesheets into the document at start;
  // the theme adds <style data-vscode> elements as it goes.
  const sheets = document.adoptedStyleSheets.filter((sheet) => !before.has(sheet))
  const toggle = (on: boolean): void => {
    const others = document.adoptedStyleSheets.filter((sheet) => !sheets.includes(sheet))
    document.adoptedStyleSheets = on ? [...others, ...sheets] : others
    for (const style of document.querySelectorAll<HTMLStyleElement>('style[data-vscode]')) {
      style.media = on ? 'screen' : 'not all'
    }
  }
  toggle(false)
  let mounted = 0

  return {
    fs,
    setOpener: (next) => {
      opener = next
    },
    setMode: (mode) => updateUserConfiguration(JSON.stringify(themeSettings(mode))),
    activateStyles: () => {
      mounted++
      toggle(true)
      return () => {
        mounted--
        if (mounted === 0) toggle(false)
      }
    },
  }
}
