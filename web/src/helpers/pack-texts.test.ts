import { i18n } from '@lib/i18n'
import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import {
  fillText,
  inputWord,
  packFailureText,
  refusalWord,
  refusalWords,
  testTexts,
} from './pack-texts'

describe('a package text with placeholders', () => {
  it('fills each placeholder with its parameter', () => {
    expect(fillText('No stroppy report: {error}', { error: 'no such file', other: 'x' })).toBe(
      'No stroppy report: no such file'
    )
    expect(
      fillText('The data disk needs {need_gb} GB, the machine has {have_gb} GB', {
        need_gb: '50',
        have_gb: '8',
      })
    ).toBe('The data disk needs 50 GB, the machine has 8 GB')
  })

  it('never shows a placeholder it has no value for', () => {
    // What the declaration did not name, or what the package did not pass.
    expect(fillText('No stroppy report: {error}', {})).toBe('No stroppy report')
    expect(fillText('No stroppy report: {error}', undefined)).toBe('No stroppy report')
    expect(fillText('a {x}, b {y}; c', { y: '2' })).toBe('a, b 2; c')
    expect(fillText('{x}', undefined)).toBe('')
  })

  it('leaves a text without placeholders and a number as it is', () => {
    expect(fillText('Replica lag above 5 s', { lag: '1' })).toBe('Replica lag above 5 s')
    expect(fillText('{n} rows', { n: 42 })).toBe('42 rows')
  })
})

describe('packFailureText', () => {
  const t = (key: string) => `<${key}>`
  it.each([
    [
      'a platform failure in its own words, with the places it names',
      {
        key: 'image_pull_failed',
        platform: 'image_pull_failed' as const,
        params: { machine: 'db-1', image: 'pg:17' },
      },
      {
        title: '<runs.pack.platformFailure.image_pull_failed>',
        detail: 'image: pg:17 · machine: db-1',
      },
    ],
    [
      'what the machine printed apart from the places',
      {
        key: 'service_not_ready',
        platform: 'service_not_ready' as const,
        params: { machine: 'engine-1', service: 'catalog', tail: 'starting\nport 9000 is busy\n' },
      },
      {
        title: '<runs.pack.platformFailure.service_not_ready>',
        detail: 'machine: engine-1 · service: catalog',
        output: 'starting\nport 9000 is busy',
      },
    ],
    [
      'a digest is no place',
      {
        key: 'closure_unavailable',
        platform: 'closure_unavailable' as const,
        params: { sha256: 'sha256:06' },
      },
      { title: '<runs.pack.platformFailure.closure_unavailable>' },
    ],
    [
      'a platform failure naming no place',
      { key: 'run_timeout', platform: 'run_timeout' as const },
      { title: '<runs.pack.platformFailure.run_timeout>', detail: undefined },
    ],
    [
      "a test's failure in the package's text",
      { key: 'report_missing', params: { file: 'r.json' } },
      { title: 'No report r.json' },
    ],
    [
      'a failure the package does not name',
      { key: 'stroppy exited 1' },
      { title: 'stroppy exited 1' },
    ],
  ])('%s', (_, failure, want) => {
    expect(packFailureText(failure, { 'failures.report_missing': 'No report {file}' }, t)).toEqual(
      want
    )
  })
})

describe('the words of declared refusals', () => {
  const initial = i18n.language
  beforeAll(() => i18n.changeLanguage('en'))
  afterAll(() => i18n.changeLanguage(initial))

  it('words the platform own refusal in the console words, without any package texts', () => {
    expect(
      refusalWord({
        key: 'disk_below_need',
        platform: 'disk_below_need',
        params: { role: 'db', disk: 'data', need_gb: '30', have_gb: '20' },
      })
    ).toBe(
      'The workload takes 30 GB on disk data of role db, the launch gives 20 GB: leave the size empty or give more'
    )
  })

  const texts = new Map([
    [
      'refusals.memtx_too_small',
      'The workload needs {need_gb} GB, the memory engine holds {have_gb} GB',
    ],
    ['refusals.ineligible_scale', 'This mode takes a standard scale factor'],
  ])

  it('fills a refusal with its parameters and leaves one without a word out', () => {
    expect(
      refusalWords(
        [
          { key: 'memtx_too_small', params: { need_gb: '100', have_gb: '8' } },
          { key: 'nobody_wrote_me' },
          { key: 'ineligible_scale', field: 'scale_factor' },
        ],
        texts
      )
    ).toEqual([
      'The workload needs 100 GB, the memory engine holds 8 GB',
      'This mode takes a standard scale factor',
    ])
  })

  it('says nothing without the texts', () => {
    expect(refusalWords([{ key: 'memtx_too_small' }])).toEqual([])
    expect(refusalWords(undefined, texts)).toEqual([])
    expect(
      refusalWord({ key: 'memtx_too_small', params: { need_gb: '1', have_gb: '0' } }, undefined)
    ).toBeUndefined()
  })
})

it("names a test's inputs by the package that declared them", () => {
  const texts = new Map([
    ['inputs.version', 'PostgreSQL version'],
    ['tests.tpcc_mysql', 'TPC-C on MySQL'],
    ['tpcc_mysql/inputs.version', 'Server version'],
    ['tpcc_mysql/hints.version', '8.0 to 8.4'],
    ['tpcc/inputs.version', 'PostgreSQL version'],
  ])
  expect(testTexts(texts, 'tpcc_mysql').get('inputs.version')).toBe('Server version')
  // Whichever order the words arrive in, the test's own win.
  const reversed = new Map([...texts].reverse())
  expect(testTexts(reversed, 'tpcc_mysql').get('inputs.version')).toBe('Server version')
  expect(testTexts(reversed, 'tpcc').get('inputs.version')).toBe('PostgreSQL version')
  expect(testTexts(texts, 'tpcc_mysql').get('hints.version')).toBe('8.0 to 8.4')
  expect(testTexts(texts, 'tpcc_mysql').get('tests.tpcc_mysql')).toBe('TPC-C on MySQL')
  expect(testTexts(texts, 'tpcc_mysql').has('tpcc/inputs.version')).toBe(false)
  expect(testTexts(texts, 'tpcc').get('inputs.version')).toBe('PostgreSQL version')
})

it.each([
  ['the test own word', new Map([['tpcc/inputs.warehouses', 'Warehouses']]), 'Warehouses'],
  ['the package word', new Map([['inputs.warehouses', 'Склады']]), 'Склады'],
  ['the key without words', undefined, 'warehouses'],
])('names an input by %s', (_, texts, word) => {
  expect(inputWord(texts, 'tpcc', 'warehouses')).toBe(word)
})
