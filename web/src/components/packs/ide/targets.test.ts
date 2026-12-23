import { i18n } from '@lib/i18n'
import { describe, expect, it } from 'vitest'
import { ALL_TESTS, runTargets } from './targets'

const t = i18n.getFixedT('en')

describe('runTargets', () => {
  it('lists all tests, then each file with its cases', () => {
    const tests = [
      { file: 'b_test.star', name: 'test_second', line: 3, column: 1 },
      { file: 'a_test.star', name: 'test_one', line: 1, column: 1 },
      { file: 'a_test.star', name: 'test_two', line: 9, column: 1 },
    ]
    expect(runTargets(tests, t)).toEqual([
      { label: 'All checks', value: ALL_TESTS },
      { label: 'a_test.star', value: 'a_test.star' },
      { label: '  test_one', value: 'a_test.star::test_one' },
      { label: '  test_two', value: 'a_test.star::test_two' },
      { label: 'b_test.star', value: 'b_test.star' },
      { label: '  test_second', value: 'b_test.star::test_second' },
    ])
  })

  it('offers all tests alone when the package has none', () => {
    expect(runTargets([], t)).toEqual([{ label: 'All checks', value: ALL_TESTS }])
  })
})
