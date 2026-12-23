import { getAccessToken, notifyAuthLost } from '@lib/auth'
import createClient, { type Middleware } from 'openapi-fetch'
import { NetworkError, toApiError } from './errors'
import { stringifyRequest } from './json'
import { apiMode } from './mode'
import type { Paths } from './types'

// Requests that start a run: a retry after a lost answer must not start a
// second one.
const IDEMPOTENT_ACTIONS =
  /(:launch|:run-now|:quick-run|:rerun|:retry-failed|:deploy)$|\/runs$|\/stands\/[^/]+\/machines$/

const auth: Middleware = {
  async onRequest({ request }) {
    request.headers.set('Authorization', `Bearer ${await getAccessToken()}`)
    if (
      request.method === 'POST' &&
      !request.headers.has('Idempotency-Key') &&
      IDEMPOTENT_ACTIONS.test(new URL(request.url).pathname)
    ) {
      request.headers.set('Idempotency-Key', crypto.randomUUID())
    }
    return request
  },
  async onResponse({ response }) {
    if (response.status === 401) notifyAuthLost()
    return response
  },
  // fetch throws a TypeError for a lost connection, and so does any mistake in
  // our own code: they part here, where only fetch can have thrown.
  onError: ({ error }) => (error instanceof TypeError ? new NetworkError(error) : undefined),
}

// One typed client for the whole app. The mock is a `fetch` implementation, so every
// query/mutation is written once against the OpenAPI types and never knows the mode.
// In mock mode the mock module is loaded lazily on first request so it never ships in the real bundle.
let mockFetchPromise: Promise<typeof fetch> | undefined
const lazyMockFetch: typeof fetch = (input, init) => {
  mockFetchPromise ??= import('./mock/fetch').then((m) => m.mockFetch)
  return mockFetchPromise.then((f) => f(input, init))
}

export const api = createClient<Paths>({
  baseUrl: '',
  fetch: apiMode === 'mock' ? lazyMockFetch : undefined,
  bodySerializer: (body) => stringifyRequest(body),
  // Every list query parameter in the contract is `style: form, explode:
  // false` (`level=error,warn`); the server rejects the repeated-key form
  // openapi-fetch sends by default.
  querySerializer: { array: { style: 'form', explode: false } },
})
api.use(auth)

// Unwrap an openapi-fetch result into data or a thrown ApiError. Use in every queryFn/mutationFn.
export async function unwrap<T>(
  p: Promise<{ data?: T; error?: unknown; response: Response }>
): Promise<NonNullable<T>> {
  const { data, error, response } = await p
  if (error !== undefined || !response.ok) throw await toApiError(response, error)
  return data as NonNullable<T>
}
