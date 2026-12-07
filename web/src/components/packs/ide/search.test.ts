import { describe, expect, it } from 'vitest'
import { findInFiles, fuzzyScore, MAX_MATCHES, replaceIn } from './search'

const PLAIN = { matchCase: false, words: false, regex: false }

describe('findInFiles', () => {
  const texts = {
    'tpcc.star': 's_measure = step("measure")\nresult = avg(over = s_measure)\n',
    'a_test.star': 'assert_window(run, S_MEASURE)\n',
  }

  it('finds every match by file then line, 1-based', () => {
    const result = findInFiles(texts, 's_measure', PLAIN)
    expect(result).toEqual({
      ok: true,
      matches: [
        {
          file: 'a_test.star',
          line: 1,
          column: 20,
          length: 9,
          preview: 'assert_window(run, S_MEASURE)',
        },
        {
          file: 'tpcc.star',
          line: 1,
          column: 1,
          length: 9,
          preview: 's_measure = step("measure")',
        },
        {
          file: 'tpcc.star',
          line: 2,
          column: 21,
          length: 9,
          preview: 'result = avg(over = s_measure)',
        },
      ],
    })
  })

  it.each([
    ['match case', { ...PLAIN, matchCase: true }, 's_measure', 2],
    ['whole words', { ...PLAIN, words: true }, 'measure', 1],
    ['regex', { ...PLAIN, regex: true }, 's_\\w+', 3],
    ['a literal with regex characters', PLAIN, '("', 1],
  ])('%s', (_, options, query, count) => {
    const result = findInFiles(texts, query, options)
    expect(result.ok && result.matches.length).toBe(count)
  })

  it('an empty query finds nothing, a broken regex is an error', () => {
    expect(findInFiles(texts, '', PLAIN)).toEqual({ ok: true, matches: [] })
    expect(findInFiles(texts, '(', { ...PLAIN, regex: true })).toEqual({
      ok: false,
      error: 'regex',
    })
  })

  it('stops at the bound', () => {
    const result = findInFiles({ big: 'a'.repeat(MAX_MATCHES + 10) }, 'a', PLAIN)
    expect(result.ok && result.matches.length).toBe(MAX_MATCHES)
  })
})

describe('replaceIn', () => {
  it('replaces every match and counts them', () => {
    expect(replaceIn('a.b a.b', 'a.b', 'x', PLAIN)).toEqual({ text: 'x x', count: 2 })
  })

  it('takes the groups with regex on', () => {
    expect(
      replaceIn('min = 1, max = 2', '(\\w+) = (\\d)', '$2:$1', { ...PLAIN, regex: true })
    ).toEqual({
      text: '1:min, 2:max',
      count: 2,
    })
  })
})

describe('fuzzyScore', () => {
  it('needs every letter in order', () => {
    expect(fuzzyScore('tpcc_test.star', 'tts')).not.toBeNull()
    expect(fuzzyScore('tpcc.star', 'xyz')).toBeNull()
  })

  it('ranks word starts and runs first', () => {
    const exact = fuzzyScore('tpcc.star', 'tpcc') ?? 0
    const scattered = fuzzyScore('the_pack_cc.star', 'tpcc') ?? 0
    expect(exact).toBeGreaterThan(scattered)
  })
})
