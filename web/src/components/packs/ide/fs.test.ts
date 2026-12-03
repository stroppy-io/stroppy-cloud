// @vitest-environment jsdom
import { URI } from '@codingame/monaco-vscode-api/vscode/vs/base/common/uri'
import {
  FileType,
  type IFileDeleteOptions,
  type IFileWriteOptions,
} from '@codingame/monaco-vscode-files-service-override'
import { describe, expect, it } from 'vitest'
import { PackFileSystem, WORKSPACE_FILE, workspaceContent } from './fs'

const ROOT = '/packs/acme/demo@v0/0.1.0'
const encoder = new TextEncoder()
const decoder = new TextDecoder()
const WRITE: IFileWriteOptions = { create: true, overwrite: true, unlock: false, atomic: false }
const DELETE: IFileDeleteOptions = { recursive: true, useTrash: false, atomic: false }

function opened(drafts: Record<string, string | null> = {}, readonly = false) {
  return {
    owner: 'acme',
    name: 'demo',
    version: '0.1.0',
    root: ROOT,
    files: {
      'pack.star': encoder.encode('version = "0.1.0"'),
      'src/main.star': encoder.encode('x = 1\n'),
      'logo.png': new Uint8Array([1, 2, 3]),
    },
    drafts,
    readonly,
  }
}

describe('PackFileSystem', () => {
  it('serves the base files with the drafts applied, read-only or not', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened({ 'src/main.star': 'x = 2\n', 'logo.png': null, 'new.star': 'n = 0\n' }))

    expect(decoder.decode(await fs.readFile(URI.file(`${ROOT}/src/main.star`)))).toBe('x = 2\n')
    expect(decoder.decode(await fs.readFile(URI.file(`${ROOT}/new.star`)))).toBe('n = 0\n')
    await expect(fs.stat(URI.file(`${ROOT}/logo.png`))).rejects.toThrow(/not found/)
    expect((await fs.stat(URI.file(`${ROOT}/pack.star`))).permissions).toBeUndefined()
    expect(decoder.decode(await fs.readFile(URI.file(`${ROOT}.base/src/main.star`)))).toBe(
      'x = 1\n'
    )
    expect((await fs.stat(URI.file(`${ROOT}.base/pack.star`))).permissions).toBe(1)
  })

  it('lists directories from the paths', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened())
    expect(await fs.readdir(URI.file(ROOT))).toEqual([
      ['pack.star', FileType.File],
      ['src', FileType.Directory],
      ['logo.png', FileType.File],
    ])
    expect((await fs.stat(URI.file(`${ROOT}/src`))).type).toBe(FileType.Directory)
    await expect(fs.readdir(URI.file(`${ROOT}/nowhere`))).rejects.toThrow(/not found/)
  })

  it('a write is a draft; the text files are what the registry takes', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened())
    const changes: string[] = []
    fs.onDraftChange((change) => changes.push(`${change.path}=${change.text ?? 'deleted'}`))

    await fs.writeFile(URI.file(`${ROOT}/src/main.star`), encoder.encode('x = 42\n'), WRITE)
    await fs.writeFile(URI.file(`${ROOT}/src/extra.star`), encoder.encode('e = 1\n'), WRITE)
    await fs.delete(URI.file(`${ROOT}/pack.star`), DELETE)

    expect(changes).toEqual([
      'src/main.star=x = 42\n',
      'src/extra.star=e = 1\n',
      'pack.star=deleted',
    ])
    expect(fs.textFiles()).toEqual({ 'src/main.star': 'x = 42\n', 'src/extra.star': 'e = 1\n' })
    expect(fs.drafts()).toEqual({
      'src/main.star': 'x = 42\n',
      'src/extra.star': 'e = 1\n',
      'pack.star': null,
    })
  })

  it('discard puts a file back to the base and removes an added one', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened({ 'src/main.star': 'x = 2\n', 'new.star': 'n = 0\n' }))
    await fs.discard('src/main.star')
    await fs.discard('new.star')
    expect(decoder.decode(await fs.readFile(URI.file(`${ROOT}/src/main.star`)))).toBe('x = 1\n')
    await expect(fs.stat(URI.file(`${ROOT}/new.star`))).rejects.toThrow(/not found/)
    expect(fs.drafts()).toEqual({})
  })

  it('a read-only package refuses writes', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened({}, true))
    await expect(
      fs.writeFile(URI.file(`${ROOT}/src/main.star`), encoder.encode('x = 2\n'), WRITE)
    ).rejects.toThrow(/read-only/)
    expect((await fs.stat(URI.file(`${ROOT}/src/main.star`))).permissions).toBe(1)
  })

  it('fetches a dependency once, read-only, when a path under it is asked for', async () => {
    const loads: string[] = []
    const fs = new PackFileSystem(async (dependency) => {
      loads.push(`${dependency.owner}/${dependency.name}@${dependency.version}`)
      return { 'stroppy.star': encoder.encode('def helper():\n    pass\n') }
    })
    fs.openPackage(opened())
    const dep = '/packs/stroppy/std@v0/0.12.0/stroppy.star'
    expect(decoder.decode(await fs.readFile(URI.file(dep)))).toBe('def helper():\n    pass\n')
    await expect(fs.stat(URI.file('/packs/stroppy/std@v0/0.12.0/other.star'))).rejects.toThrow(
      /not found/
    )
    expect(loads).toEqual(['stroppy/std@0.12.0'])
    await expect(fs.writeFile(URI.file(dep), encoder.encode('x'), WRITE)).rejects.toThrow(
      /read-only/
    )
  })

  it('serves the multi-root workspace file naming the package folder', async () => {
    const fs = new PackFileSystem(async () => ({}))
    fs.openPackage(opened())
    expect(JSON.parse(decoder.decode(await fs.readFile(URI.file(WORKSPACE_FILE))))).toEqual({
      folders: [{ path: ROOT, name: 'acme/demo' }],
    })
    expect(workspaceContent({ root: ROOT, owner: 'acme', name: 'demo' })).toContain(ROOT)
  })
})
