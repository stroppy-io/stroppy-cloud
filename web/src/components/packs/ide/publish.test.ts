import { describe, expect, it } from 'vitest'
import { changedPaths, publishTexts, versionCandidates } from './publish'

describe('versionCandidates', () => {
  it('offers the next rc of the latest release first, then the existing rc versions newest first', () => {
    expect(versionCandidates('1.2.0', ['1.2.0', '1.2.0-rc.2', '1.2.0-rc.1', '1.1.0'])).toEqual([
      { version: '1.2.0-rc.1', kind: 'next' },
      { version: '1.2.0-rc.2', kind: 'rc' },
    ])
  })

  it('counts on from an rc that is the latest itself', () => {
    expect(versionCandidates('1.2.0-rc.3', ['1.2.0-rc.3'])[0]).toEqual({
      version: '1.2.0-rc.4',
      kind: 'next',
    })
  })
})

describe('publishTexts', () => {
  it('bumps pack.star to the published version and keeps every other file', () => {
    const texts = publishTexts(
      { 'pack.star': 'pack(name = "a/b", version = "0.1.0")', 'x.star': 'x = 1\n' },
      '0.1.0-rc.1'
    )
    expect(texts).toEqual({
      ok: true,
      texts: { 'pack.star': 'pack(name = "a/b", version = "0.1.0-rc.1")', 'x.star': 'x = 1\n' },
    })
  })

  it('bumps test.star of a test', () => {
    expect(publishTexts({ 'test.star': 'test("a/b", "0.1.0")' }, '0.1.0-rc.1')).toEqual({
      ok: true,
      texts: { 'test.star': 'test("a/b", "0.1.0-rc.1")' },
    })
  })

  it('refuses files without a manifest', () => {
    expect(publishTexts({ 'x.star': 'x = 1\n' }, '0.1.0-rc.1')).toEqual({
      ok: false,
      reason: 'noManifest',
    })
  })
})

describe('changedPaths', () => {
  it('names added, modified and deleted files against the base', () => {
    expect(
      changedPaths(
        { 'a.star': '1', 'b.star': '2', 'c.star': '3' },
        { 'a.star': '1', 'b.star': 'changed', 'd.star': 'new' }
      )
    ).toEqual([
      { path: 'b.star', kind: 'modified' },
      { path: 'd.star', kind: 'added' },
      { path: 'c.star', kind: 'deleted' },
    ])
  })
})
