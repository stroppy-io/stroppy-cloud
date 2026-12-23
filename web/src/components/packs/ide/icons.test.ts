import { describe, expect, it } from 'vitest'
import { fileIcon, hasIcon, iconUrl, isTestFile, symbolIcon } from './icons'
import { SYMBOL_KIND } from './symbols'

describe('fileIcon', () => {
  it.each([
    ['pack.star', 'file-manifest'],
    ['test.star', 'file-manifest'],
    ['tpcc_test.star', 'file-bazel'],
    ['lib/tpcc.star', 'file-bazel'],
    ['locales/en.json', 'file-i18n'],
    ['testdata/report.json', 'file-json'],
    ['README.md', 'file-markdown'],
    ['schema.sql', 'file-sql'],
    ['logo.PNG', 'file-image'],
    ['LICENSE', 'file-text'],
    ['blob.bin', 'file-unknown'],
  ])('%s is %s', (path, icon) => {
    expect(fileIcon(path)).toBe(icon)
  })
})

describe('isTestFile', () => {
  it.each([
    ['tpcc_test.star', true],
    ['/packs/acme/x@v0/1/tpcc_test.star', true],
    ['tpcc.star', false],
    ['x_test.star.bak', false],
  ])('%s → %s', (path, want) => {
    expect(isTestFile(path)).toBe(want)
  })
})

describe('the vendored set', () => {
  const used = [
    ...['pack.star', 'a_test.star', 'a.star', 'locales/en.json', 'x.json', 'x.md', 'x.txt', 'x.sql']
      .concat(['x.yaml', 'x.csv', 'x.sh', 'x.toml', 'x.html', 'x.js', 'x.ts', 'x.png', 'x.bin'])
      .map(fileIcon),
    ...Object.values(SYMBOL_KIND).map(symbolIcon),
  ]

  it.each(used)('has %s in both themes', (name) => {
    expect(hasIcon(name)).toBe(true)
    expect(iconUrl(name, true)).not.toBe('')
  })
})
