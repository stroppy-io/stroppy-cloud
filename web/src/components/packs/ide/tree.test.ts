import { describe, expect, it } from 'vitest'
import { baseName, buildTree, checkNewPath, parentOf } from './tree'

describe('buildTree', () => {
  it('nests the paths, folders first, each level by name', () => {
    expect(
      buildTree(['tpcc.star', 'locales/ru.json', 'pack.star', 'locales/en.json', 'a/b/c.star'])
    ).toEqual([
      {
        kind: 'folder',
        name: 'a',
        path: 'a',
        children: [
          {
            kind: 'folder',
            name: 'b',
            path: 'a/b',
            children: [{ kind: 'file', name: 'c.star', path: 'a/b/c.star' }],
          },
        ],
      },
      {
        kind: 'folder',
        name: 'locales',
        path: 'locales',
        children: [
          { kind: 'file', name: 'en.json', path: 'locales/en.json' },
          { kind: 'file', name: 'ru.json', path: 'locales/ru.json' },
        ],
      },
      { kind: 'file', name: 'pack.star', path: 'pack.star' },
      { kind: 'file', name: 'tpcc.star', path: 'tpcc.star' },
    ])
  })

  it('an empty package is an empty tree', () => {
    expect(buildTree([])).toEqual([])
  })
})

describe('paths', () => {
  it.each([
    ['locales/en.json', 'locales', 'en.json'],
    ['pack.star', '', 'pack.star'],
    ['a/b/c.star', 'a/b', 'c.star'],
  ])('%s sits in "%s" as %s', (path, parent, name) => {
    expect(parentOf(path)).toBe(parent)
    expect(baseName(path)).toBe(name)
  })
})

describe('checkNewPath', () => {
  const existing = ['pack.star', 'locales/en.json']
  it.each([
    ['', 'empty'],
    ['   ', 'empty'],
    ['../x.star', 'invalid'],
    ['a//b.star', 'invalid'],
    ['with space.star', 'invalid'],
    ['pack.star', 'exists'],
    ['locales', 'exists'],
    ['locales/ru.json', null],
    ['logs.star', null],
  ])('"%s" is %s', (path, problem) => {
    expect(checkNewPath(path, existing)).toBe(problem)
  })
})
