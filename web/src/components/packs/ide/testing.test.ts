import { describe, expect, it } from 'vitest'
import { discoverTests, failedIn, messageOf, outcomeOf } from './testing'

describe('discoverTests', () => {
  it('finds test_* functions of *_test.star with their lines', () => {
    expect(
      discoverTests({ 'tpcc_test.star': 'load("x.star", "x")\n\ndef test_small():\n    pass\n' })
    ).toEqual([{ file: 'tpcc_test.star', name: 'test_small', line: 3 }])
  })

  it('finds a function under @test in any file', () => {
    expect(discoverTests({ 'tpcc.star': '@test\ndef checks_the_stand():\n    pass\n' })).toEqual([
      { file: 'tpcc.star', name: 'checks_the_stand', line: 2 },
    ])
  })

  it('leaves helpers and test_* functions of other files alone', () => {
    expect(
      discoverTests({ 'tpcc.star': 'def test_like():\n    pass\n', 'h.star': 'def helper():\n' })
    ).toEqual([])
  })
})

describe('check results as test outcomes', () => {
  const passed = { file: 'a_test.star', name: 'test_a', line: 3, ok: true }
  const failed = {
    file: 'a_test.star',
    name: 'test_b',
    line: 9,
    ok: false,
    error: 'stand too small',
    detail: 'disk = 10 GiB',
  }

  it('tells passed from failed and shows the error with its detail', () => {
    expect(outcomeOf(passed)).toBe('passed')
    expect(outcomeOf(failed)).toBe('failed')
    expect(messageOf(failed)).toBe('stand too small\ndisk = 10 GiB')
    expect(messageOf(passed)).toBe('')
  })

  it('names the failed tests to rerun', () => {
    expect(failedIn({ ok: false, diagnostics: [], tests: [passed, failed] })).toEqual([
      'a_test.star::test_b',
    ])
  })
})
