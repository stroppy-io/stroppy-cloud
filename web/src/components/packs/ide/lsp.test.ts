import { afterEach, describe, expect, it, vi } from 'vitest'
import { LspRefused } from '../connection'
import { doorSocket } from '../lsp'

// The door's socket resolves only when the upgrade answered: the browser
// sends nothing before (a send on a connecting socket throws), and a
// refusal (401, 403, 404) is the error event before any open.
class FakeSocket {
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  onclose: ((event: { code: number }) => void) | null = null
  constructor(
    public url: string,
    public protocols: string[]
  ) {}
  addEventListener(type: 'open' | 'error' | 'close', cb: (event?: { code: number }) => void) {
    if (type === 'open') this.onopen = cb
    if (type === 'error') this.onerror = cb
    if (type === 'close') this.onclose = cb
  }
  close() {}
}

// stubSocket replaces WebSocket with a constructor that keeps its last
// instance; the test fires its events through the getter.
function stubSocket(): () => FakeSocket {
  let last: FakeSocket | undefined
  vi.stubGlobal('WebSocket', function socket(url: string, protocols: string[]) {
    last = new FakeSocket(url, protocols)
    return last
  })
  return () => {
    if (!last) throw new Error('no socket was created')
    return last
  }
}

function outcome(pending: Promise<WebSocket>): Promise<string> {
  return pending.then(
    () => 'resolved',
    (error: unknown) =>
      error instanceof LspRefused ? `refused ${error.code ?? ''}`.trim() : 'other'
  )
}

describe('doorSocket', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('offers the token as a subprotocol and resolves on the open', async () => {
    const socket = stubSocket()
    const pending = doorSocket('ws://x/door?owner=a', 'stc_abc')
    let settled = false
    void pending.then(() => {
      settled = true
    })
    await new Promise((resolve) => setTimeout(resolve, 10))
    expect(settled).toBe(false)
    socket().onopen?.()
    await pending
    expect(socket().protocols[0]).toBe('stroppy.v1')
    expect(socket().url).not.toContain('stc_abc')
  })

  it('refuses when the door rejects the upgrade', async () => {
    const socket = stubSocket()
    const result = outcome(doorSocket('ws://x/door', 'stc_abc'))
    socket().onerror?.()
    await expect(result).resolves.toBe('refused')
  })

  it('names the close code when the socket closes before opening', async () => {
    const socket = stubSocket()
    const result = outcome(doorSocket('ws://x/door', 'stc_abc'))
    socket().onclose?.({ code: 1008 })
    await expect(result).resolves.toBe('refused 1008')
  })
})
