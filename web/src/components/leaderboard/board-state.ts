import type { QueryStatus } from '@tanstack/react-query'

export function boardState(rated: QueryStatus, hasName: boolean, rows: QueryStatus) {
  if (rated === 'error') return 'error'
  if (rated === 'pending') return 'loading'
  if (!hasName) return 'empty'
  if (rows === 'pending') return 'loading'
  return rows === 'error' ? 'error' : 'ready'
}
