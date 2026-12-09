import { describe, expect, it } from 'vitest'
import { isPrimaryRole, roleIcon } from './roles'

describe('package role keys', () => {
  it.each([
    'worker_custom',
    'constructor',
    'toString',
    '__proto__',
  ])('uses the neutral icon for %s', (key) => {
    expect(roleIcon(key)).toBe('cube')
    expect(isPrimaryRole(key)).toBe(false)
  })
})
