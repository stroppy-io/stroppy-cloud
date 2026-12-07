import { describe, expect, it } from 'vitest'
import { discoverTests, messageOf } from './testing'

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

describe('messageOf', () => {
  const passed = { file: 'a_test.star', name: 'test_a', line: 3, ok: true, duration_ms: 4 }
  const failed = {
    file: 'a_test.star',
    name: 'test_b',
    line: 9,
    ok: false,
    error: 'stand too small',
    detail: 'disk = 10 GiB',
    duration_ms: 12,
  }

  it('shows the error with its backtrace, nothing for a pass', () => {
    expect(messageOf(failed)).toBe('stand too small\ndisk = 10 GiB')
    expect(messageOf(passed)).toBe('')
  })
})
