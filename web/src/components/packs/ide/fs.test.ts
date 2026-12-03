// @vitest-environment jsdom
import { URI } from '@codingame/monaco-vscode-api/vscode/vs/base/common/uri'
import {
  FileType,
  type IFileDeleteOptions,
  type IFileWriteOptions,
} from '@codingame/monaco-vscode-files-service-override'
import { describe, expect, it } from 'vitest'
import { isOpenFor, PackFileSystem, packageRoot, WORKSPACE_FILE, workspaceContent } from './fs'

const ROOT = '/packs/acme/demo@v0/0.1.0'
const encoder = new TextEncoder()
const decoder = new TextDecoder()
const WRITE: IFileWriteOptions = { create: true, overwrite: true, unlock: false, atomic: false }
const DELETE: IFileDeleteOptions = { recursive: true, useTrash: false, atomic: false }
const noDependencies = async (): Promise<Record<string, Uint8Array>> => ({})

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
    const fs = new PackFileSystem()
    fs.openPackage(
      opened({ 'src/main.star': 'x = 2\n', 'logo.png': null, 'new.star': 'n = 0\n' }),
      noDependencies
    )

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
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    expect(await fs.readdir(URI.file(ROOT))).toEqual([
      ['pack.star', FileType.File],
      ['src', FileType.Directory],
      ['logo.png', FileType.File],
    ])
    expect((await fs.stat(URI.file(`${ROOT}/src`))).type).toBe(FileType.Directory)
    await expect(fs.readdir(URI.file(`${ROOT}/nowhere`))).rejects.toThrow(/not found/)
  })

  it('a write is a draft; the text files are what the registry takes', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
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
    const fs = new PackFileSystem()
    fs.openPackage(opened({ 'src/main.star': 'x = 2\n', 'new.star': 'n = 0\n' }), noDependencies)
    await fs.discard('src/main.star')
    await fs.discard('new.star')
    expect(decoder.decode(await fs.readFile(URI.file(`${ROOT}/src/main.star`)))).toBe('x = 1\n')
    await expect(fs.stat(URI.file(`${ROOT}/new.star`))).rejects.toThrow(/not found/)
    expect(fs.drafts()).toEqual({})
  })

  it('a read-only package refuses writes', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened({}, true), noDependencies)
    await expect(
      fs.writeFile(URI.file(`${ROOT}/src/main.star`), encoder.encode('x = 2\n'), WRITE)
    ).rejects.toThrow(/read-only/)
    expect((await fs.stat(URI.file(`${ROOT}/src/main.star`))).permissions).toBe(1)
  })

  it('fetches a dependency once, read-only, when a path under it is asked for', async () => {
    const loads: string[] = []
    const fs = new PackFileSystem()
    fs.openPackage(opened(), async (dependency) => {
      loads.push(`${dependency.owner}/${dependency.name}@${dependency.version}`)
      return { 'stroppy.star': encoder.encode('def helper():\n    pass\n') }
    })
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
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    expect(JSON.parse(decoder.decode(await fs.readFile(URI.file(WORKSPACE_FILE))))).toEqual({
      folders: [{ path: ROOT, name: 'acme/demo' }],
    })
    expect(workspaceContent({ root: ROOT, owner: 'acme', name: 'demo' })).toContain(ROOT)
  })

  // A second mount (another package, another tenant) binds its own session:
  // the first package's files and drafts are gone, dependencies come
  // through the new loader, and the old package is no longer "open".
  it('another package takes the editor over: the old files and drafts leave, the loader is the new session’s', async () => {
    const fs = new PackFileSystem()
    const firstLoader = async (): Promise<Record<string, Uint8Array>> => {
      throw new Error('the first session’s loader must not be used again')
    }
    fs.openPackage(opened({ 'src/main.star': 'x = 2\n' }), firstLoader)
    await fs.writeFile(URI.file(`${ROOT}/src/extra.star`), encoder.encode('e = 1\n'), WRITE)
    expect(fs.drafts()).toEqual({ 'src/main.star': 'x = 2\n', 'src/extra.star': 'e = 1\n' })

    const OTHER = '/packs/stroppy/other@v0/2.0.0'
    const secondLoader = async (): Promise<Record<string, Uint8Array>> => ({
      'dep.star': encoder.encode('d = 1\n'),
    })
    fs.openPackage(
      {
        owner: 'stroppy',
        name: 'other',
        version: '2.0.0',
        root: OTHER,
        files: { 'pack.star': encoder.encode('version = "2.0.0"') },
        drafts: {},
        readonly: true,
      },
      secondLoader
    )

    expect(fs.root).toBe(OTHER)
    await expect(fs.stat(URI.file(`${ROOT}/pack.star`))).rejects.toThrow(/not found/)
    await expect(fs.stat(URI.file(`${ROOT}/src/extra.star`))).rejects.toThrow(/not found/)
    await expect(fs.stat(URI.file(`${ROOT}.base/pack.star`))).rejects.toThrow(/not found/)
    expect(fs.textFiles()).toEqual({ 'pack.star': 'version = "2.0.0"' })
    expect(fs.drafts()).toEqual({})
    expect(
      decoder.decode(await fs.readFile(URI.file('/packs/stroppy/std@v0/0.12.0/dep.star')))
    ).toBe('d = 1\n')
    expect(JSON.parse(decoder.decode(await fs.readFile(URI.file(WORKSPACE_FILE))))).toEqual({
      folders: [{ path: OTHER, name: 'stroppy/other' }],
    })
  })
})

describe('the session guard', () => {
  it('names the package root by the server’s convention', () => {
    expect(packageRoot({ owner: 'acme', name: 'demo', version: '0.1.0' })).toBe(ROOT)
  })

  it('a verb is open for its own package only', () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    const own = { owner: 'acme', name: 'demo', version: '0.1.0' }
    expect(isOpenFor(fs, own)).toBe(true)
    expect(isOpenFor(fs, { ...own, version: '0.2.0' })).toBe(false)
    expect(isOpenFor(fs, { ...own, owner: 'stroppy' })).toBe(false)
    fs.openPackage(
      {
        owner: 'stroppy',
        name: 'other',
        version: '2.0.0',
        root: '/packs/stroppy/other@v0/2.0.0',
        files: {},
        drafts: {},
        readonly: false,
      },
      noDependencies
    )
    expect(isOpenFor(fs, own)).toBe(false)
    expect(isOpenFor(fs, { owner: 'stroppy', name: 'other', version: '2.0.0' })).toBe(true)
  })
})
