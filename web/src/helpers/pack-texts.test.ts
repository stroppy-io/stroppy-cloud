import { describe, expect, it } from 'vitest'
import ru from '../../../packs/stroppy/postgres-tpcc@v0/locales/ru.json'
import { encodeBase64 } from './base64'
import { fillText, packFailureText, releaseTexts } from './pack-texts'

const file = (text: string) => ({ sha256: 'hash', content: encodeBase64(text) })
describe('release dictionary', () => {
  it('reads the selected language from the manifest directory and keeps flat keys', () => {
    const texts = releaseTexts(
      { 'lang/ru.json': file(JSON.stringify(ru)), 'lang/en.json': file('wrong locale') },
      'lang',
      'ru-RU'
    )
    expect(texts?.get('inputs.replicas')).toBe(ru['inputs.replicas'])
  })
  const invalidFiles: Record<string, ReturnType<typeof file>>[] = [
    {},
    { 'lang/en.json': file('not JSON') },
    { 'lang/en.json': file('{"oops":3}') },
  ]
  it.each(invalidFiles)('refuses a missing or invalid dictionary', (files) =>
    expect(releaseTexts(files, 'lang', 'en')).toBeUndefined())
})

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
