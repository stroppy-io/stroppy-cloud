import { expect, it } from 'vitest'
import { tokenMatches, tokenSearch } from './token-search'

const now = Date.parse('2026-01-01T00:00:00Z')
it.each([
  ['CI', 'active', undefined, true],
  ['other', 'active', undefined, false],
  ['ci', 'expired', '2026-01-01T00:00:00Z', true],
  ['', 'expired', undefined, false],
  ['', 'active', '2025-01-01T00:00:00Z', false],
] as const)('search %s, %s, expiry %s', (q, state, expires_at, want) => {
  const search = tokenSearch.parse({ q, state })
  expect(tokenMatches({ name: 'ci bot', expires_at }, search, now)).toBe(want)
})
