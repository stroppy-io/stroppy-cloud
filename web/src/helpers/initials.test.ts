import { describe, expect, it } from 'vitest'
import { initialsOf } from './initials'

describe('initialsOf', () => {
  it.each([
    ['postgres-tpcc', 'PT'],
    ['postgres-demo', 'PD'],
    ['s3-compat', 'SC'],
    ['stroppy/std', 'ST'],
    ['std', 'ST'],
    ['x', 'X'],
    ['pack.star', 'PS'],
    ['my_pack', 'MP'],
    ['a', 'A'],
    ['', ''],
    ['--', ''],
  ])('%s → %s', (name, want) => {
    expect(initialsOf(name)).toBe(want)
  })
})
