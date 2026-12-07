// @vitest-environment jsdom
import { URI } from '@codingame/monaco-vscode-api/vscode/vs/base/common/uri'
import {
  FileType,
  type IFileDeleteOptions,
  type IFileWriteOptions,
} from '@codingame/monaco-vscode-files-service-override'
import { describe, expect, it } from 'vitest'
import { PackFileSystem } from './fs'
import { packageRoot } from './package-path'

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
  it('serves a core module stub from the session, read-only, once', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    const asked: string[] = []
    fs.setStubLoader(async (path) => {
      asked.push(path)
      return 'def service(key):\n    """service"""\n'
    })

    const stub = URI.file('/abi/@stand.star')
    expect(decoder.decode(await fs.readFile(stub))).toContain('def service(key)')
    expect((await fs.stat(stub)).permissions).toBe(1)
    await fs.readFile(stub)
    expect(asked).toEqual(['/abi/@stand.star'])
    await expect(fs.writeFile(stub, encoder.encode('x'), WRITE)).rejects.toThrow(/read-only/)
  })

  it('a stub the session does not know is not found', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    fs.setStubLoader(async () => null)
    await expect(fs.readFile(URI.file('/abi/@nothing.star'))).rejects.toThrow(/not found/)
  })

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

  it('lists the package files and deletes a folder with its files', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened({ 'src/extra.star': 'e = 1\n' }), noDependencies)
    expect(fs.files()).toEqual(['logo.png', 'pack.star', 'src/extra.star', 'src/main.star'])
    expect(fs.has(`${ROOT}/src/main.star`)).toBe(true)

    await fs.delete(URI.file(`${ROOT}/src`), DELETE)
    expect(fs.files()).toEqual(['logo.png', 'pack.star'])
    expect(fs.has(`${ROOT}/src/main.star`)).toBe(false)
    await expect(fs.delete(URI.file(`${ROOT}/src`), DELETE)).rejects.toThrow(/not found/)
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

  it('reads a dependency on another major and rejects a mismatched major in its URI', async () => {
    const fs = new PackFileSystem(),
      calls: string[] = []
    fs.openPackage(opened(), async (dep) => {
      calls.push(dep.version)
      return { 'dep.star': encoder.encode('one') }
    })
    const wrong = URI.file('/packs/acme/lib@v0/1.2.0-rc.1/dep.star')
    await expect(fs.readFile(wrong)).rejects.toThrow(/not found/)
    expect(
      decoder.decode(await fs.readFile(URI.file('/packs/acme/lib@v1/1.2.0-rc.1/dep.star')))
    ).toBe('one')
    expect(calls).toEqual(['1.2.0-rc.1'])
  })

  it('shares pending loads and retries a failed read', async () => {
    const fs = new PackFileSystem()
    let tries = 0
    fs.openPackage(opened(), async () => {
      if (++tries === 1) throw new Error('offline')
      return { 'dep.star': encoder.encode('ok') }
    })
    const file = URI.file('/packs/acme/lib@v0/0.1.0/dep.star')
    await expect(fs.readFile(file)).rejects.toThrow('offline')
    const both = await Promise.all([fs.readFile(file), fs.readFile(file)])
    expect(both.map((bytes) => decoder.decode(bytes))).toEqual(['ok', 'ok'])
    expect(tries).toBe(2)
  })

  it('discards a dependency response from a replaced session', async () => {
    const fs = new PackFileSystem()
    let finish = () => {}
    fs.openPackage(
      opened(),
      () =>
        new Promise((resolve) => {
          finish = () => resolve({ 'dep.star': encoder.encode('old') })
        })
    )
    const file = URI.file('/packs/acme/lib@v0/0.1.0/dep.star')
    const old = fs.readFile(file)
    fs.openPackage(opened(), async () => ({ 'dep.star': encoder.encode('new') }))
    finish()
    await expect(old).rejects.toThrow(/not found/)
    expect(decoder.decode(await fs.readFile(file))).toBe('new')
  })

  it('directory and stat reads do not complete against the next mount at the same URI', async () => {
    const fs = new PackFileSystem()
    fs.openPackage(opened(), noDependencies)
    const oldList = fs.readdir(URI.file(ROOT)),
      oldStat = fs.stat(URI.file(`${ROOT}/src/main.star`))
    fs.openPackage(opened({ 'later.star': 'second mount' }), noDependencies)
    const results = await Promise.allSettled([oldList, oldStat])
    expect(results.map((v) => v.status)).toEqual(['rejected', 'rejected'])
    expect((await fs.readdir(URI.file(ROOT))).map(([name]) => name)).toContain('later.star')
  })
  it('a local file change cannot resume in the mount that follows', async () => {
    const fs = new PackFileSystem(),
      uri = URI.file(`${ROOT}/src/main.star`)
    fs.openPackage(opened(), noDependencies)
    const write = fs.writeFile(uri, encoder.encode('first mount'), WRITE)
    const rename = fs.rename(uri, URI.file(`${ROOT}/old.star`), { overwrite: false })
    fs.openPackage(opened({ 'src/main.star': 'new mount' }), noDependencies)
    await Promise.all([write, rename])
    expect(fs.textFiles()['src/main.star']).toBe('new mount')
    expect(fs.has(`${ROOT}/old.star`)).toBe(false)
  })

  it('the workspace folder is every package: a directory before and after a package opens', async () => {
    const fs = new PackFileSystem()
    expect(fs.workspace.path).toBe('/packs')
    expect((await fs.stat(fs.workspace)).type).toBe(FileType.Directory)
    fs.openPackage(opened(), noDependencies)
    expect((await fs.stat(fs.workspace)).type).toBe(FileType.Directory)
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

    const OTHER = '/packs/stroppy/other@v2/2.0.0'
    const secondLoader = async (): Promise<Record<string, Uint8Array>> => ({
      'dep.star': encoder.encode('d = 1\n'),
    })
    fs.openPackage(
      {
        owner: 'stroppy',
        name: 'other',
        version: '2.0.0',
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
  })
})

describe('the session guard', () => {
  it('does not treat two mounts of the same release as the same editing session', () => {
    const fs = new PackFileSystem()
    const first = fs.openPackage(opened(), noDependencies)
    expect(first.current()).toBe(true)
    const next = fs.openPackage(opened(), noDependencies)
    expect(first.current()).toBe(false)
    expect(next.current()).toBe(true)
    expect(first.root).toBe(next.root)
  })

  it('names the package root by the server’s convention', () => {
    expect(packageRoot({ owner: 'acme', name: 'demo', version: '0.1.0' })).toBe(ROOT)
  })

  it('keeps the owner’s root when a different package is mounted', () => {
    const fs = new PackFileSystem()
    const own = fs.openPackage(opened(), noDependencies)
    const other = fs.openPackage(
      { ...opened(), owner: 'stroppy', name: 'other', version: '2.0.0' },
      noDependencies
    )
    expect(own.root).toBe(ROOT)
    expect(own.current()).toBe(false)
    expect(other.root).toBe('/packs/stroppy/other@v2/2.0.0')
  })
})
