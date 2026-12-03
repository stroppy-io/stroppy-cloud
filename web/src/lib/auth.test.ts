// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getAccessToken, getDevToken, hasSession, logout, setKratosBase, setToken } from './auth'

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

  it('a typed development token is the bearer in every mode, and Kratos is not asked', async () => {
    setToken('dev')
    const fetchMock = stubWhoami(false)
    expect(await getAccessToken()).toBe('dev')
    expect(await hasSession('kratos')).toBe(true)
    expect(await hasSession('dev')).toBe(true)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('kratos mode without a token asks Kratos: a cookie session is a session, a refusal is not', async () => {
    stubWhoami(false)
    expect(await hasSession('kratos')).toBe(false)

    stubWhoami(true, { tokenized: 'jwt.from.kratos' })
    expect(await hasSession('kratos')).toBe(true)
    expect(await getAccessToken()).toBe('jwt.from.kratos')
    expect(localStorage.getItem('stroppy.token')).toBe('jwt.from.kratos')
  })

  it('dev mode needs no proof', async () => {
    const fetchMock = stubWhoami(false)
    expect(await hasSession('dev')).toBe(true)
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('logout forgets the development token with the session', async () => {
    setToken('dev')
    setKratosBase('')
    await logout()
    expect(getDevToken()).toBe('')
  })
})
