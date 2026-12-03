// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccessToken, hasSession, logout, setKratosBase, setToken } from './auth'

// whoami is Kratos's answer to "signed in?": the test decides it.
function stubWhoami(ok: boolean, body: unknown = {}) {
  const fetchMock = vi.fn(async () => ({ ok, status: ok ? 200 : 401, json: async () => body }))
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('the session source', () => {
  beforeEach(() => {
    localStorage.clear()
    setKratosBase('http://stand.test/v1')
  })

  afterEach(() => vi.unstubAllGlobals())

  it('kratos mode asks Kratos: a cookie session is a session, a refusal is not', async () => {
    stubWhoami(false)
    expect(await hasSession('kratos')).toBe(false)

    stubWhoami(true, { tokenized: 'jwt.from.kratos' })
    expect(await hasSession('kratos')).toBe(true)
    expect(await getAccessToken()).toBe('jwt.from.kratos')
    expect(localStorage.getItem('stroppy.token')).toBe('jwt.from.kratos')
  })

  it('kratos mode never takes a typed token for a session', async () => {
    setToken('dev')
    const fetchMock = stubWhoami(false)
    expect(await hasSession('kratos')).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('dev mode needs no proof: the typed token is the bearer', async () => {
    setKratosBase('')
    const fetchMock = stubWhoami(false)
    setToken('dev-alice')
    expect(await hasSession('dev')).toBe(true)
    expect(await getAccessToken()).toBe('dev-alice')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('logout forgets the stored token with the session', async () => {
    setToken('dev-alice')
    setKratosBase('')
    await logout()
    expect(localStorage.getItem('stroppy.token')).toBeNull()
  })
})
