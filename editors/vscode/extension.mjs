// Stroppy Pack for VS Code: a thin wrapper that starts the platform's own
// language server (`stroppy-cloud pack lsp`, stdio) for Starlark files and
// wires it to the editor. Every feature is the server's; nothing is
// implemented here.
import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import { commands, window, workspace } from 'vscode'
import { Executable, LanguageClient, TransportKind } from 'vscode-languageclient/node.js'

export async function activate(context) {
  const config = workspace.getConfiguration('stroppyPack')
  const binary = config.get('serverPath')
  if (!findBinary(binary)) {
    void window.showErrorMessage(
      `Stroppy Pack: ${binary} not found; set stroppyPack.serverPath to the stroppy-cloud binary`,
    )
    return
  }

  const args = ['pack', 'lsp']
  const root = config.get('packsRoot')
  if (root) args.push('--packs', root)

  const server = new Executable(binary, args, { transport: TransportKind.stdio })
  const client = new LanguageClient('starlark', 'Stroppy Pack', server, {
    documentSelector: [{ language: 'starlark', scheme: 'file' }],
    outputChannelName: 'Stroppy Pack',
  })

  context.subscriptions.push(
    client,
    commands.registerCommand('stroppy.packTest', (file) =>
      client.sendRequest('workspace/executeCommand', {
        command: 'stroppy.packTest',
        arguments: [file],
      }),
    ),
  )

  await client.start()
}

export async function deactivate() {}

// findBinary reports whether the configured binary exists as a file or on
// the PATH.
function findBinary(binary) {
  if (binary.includes('/') || binary.includes('\\')) return existsSync(binary)
  const paths = (process.env.PATH ?? '').split(process.platform === 'win32' ? ';' : ':')
  return paths.some((dir) => existsSync(resolve(dir, binary)))
}
