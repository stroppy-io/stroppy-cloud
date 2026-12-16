import type { ApiToken } from '@api/types'
import { z } from 'zod'

export const tokenSearch = z.object({
  q: z.string().optional().catch(undefined),
  state: z.enum(['active', 'expired']).optional().catch(undefined),
})
export type TokenSearch = z.infer<typeof tokenSearch>
export function tokenExpired(token: Pick<ApiToken, 'expires_at'>, now: number) {
  return !!token.expires_at && Date.parse(token.expires_at) <= now
}
export function tokenMatches(
  token: Pick<ApiToken, 'name' | 'expires_at'>,
  search: TokenSearch,
  now: number
) {
  const matches = !search.state || (search.state === 'expired') === tokenExpired(token, now)
  return matches && token.name.toLowerCase().includes(search.q?.trim().toLowerCase() ?? '')
}
