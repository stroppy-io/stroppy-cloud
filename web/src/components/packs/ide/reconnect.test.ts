import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest'
import { type LinkState, RECONNECT, renewer, Supervisor } from './reconnect'

// harness drives a supervisor whose connect answers from a script: each
// attempt takes the next outcome (true opens, false fails).
function harness(outcomes: boolean[]) {
  const states: LinkState[] = []
  let attempts = 0
  const supervisor = new Supervisor(
    async () => {
      attempts++
      return outcomes.shift() ?? false
    },
    (state) => states.push(state),
    () => 0.5
  )
  return { supervisor, states, attempts: () => attempts }
}

describe('Supervisor', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  test('opens on the first attempt', async () => {
    const h = harness([true])
    await h.supervisor.start()
    expect(h.states).toEqual(['connecting', 'open'])
  })

  test('a drop reconnects quietly after a short pause', async () => {
    const h = harness([true, true])
    await h.supervisor.start()
    h.supervisor.dropped()
    expect(h.states.at(-1)).toBe('reconnecting')
    await vi.advanceTimersByTimeAsync(RECONNECT.firstDelayMs)
    expect(h.states.at(-1)).toBe('open')
    expect(h.attempts()).toBe(2)
  })

  test('failed attempts back off and give up only after the window', async () => {
    const h = harness([true])
    await h.supervisor.start()
    h.supervisor.dropped()
    await vi.advanceTimersByTimeAsync(RECONNECT.giveUpAfterMs - 1)
    expect(h.states.at(-1)).toBe('reconnecting')
    const tried = h.attempts()
    // Backoff: far fewer attempts than one per first delay.
    expect(tried).toBeLessThan(RECONNECT.giveUpAfterMs / RECONNECT.firstDelayMs)
    await vi.advanceTimersByTimeAsync(RECONNECT.maxDelayMs * 2)
    expect(h.states.at(-1)).toBe('closed')
    const settled = h.attempts()
    await vi.advanceTimersByTimeAsync(RECONNECT.giveUpAfterMs)
    expect(h.attempts()).toBe(settled)
  })

  test('retryNow after giving up starts a fresh round at once', async () => {
    const h = harness([false])
    await h.supervisor.start()
    await vi.advanceTimersByTimeAsync(RECONNECT.giveUpAfterMs + RECONNECT.maxDelayMs * 2)
    expect(h.states.at(-1)).toBe('closed')
    const before = h.attempts()
    await h.supervisor.retryNow()
    expect(h.attempts()).toBe(before + 1)
  })

  test('a drop while an attempt is pending does not start a second one', async () => {
    const h = harness([true, true])
    await h.supervisor.start()
    h.supervisor.dropped()
    h.supervisor.dropped()
    await vi.advanceTimersByTimeAsync(RECONNECT.firstDelayMs)
    expect(h.attempts()).toBe(2)
  })

  test('nothing happens after dispose', async () => {
    const h = harness([true, true])
    await h.supervisor.start()
    h.supervisor.dropped()
    h.supervisor.dispose()
    await vi.advanceTimersByTimeAsync(RECONNECT.giveUpAfterMs)
    expect(h.attempts()).toBe(1)
  })
})

describe('renewer', () => {
  test.each([
    { name: 'same token sends nothing', tokens: ['a'], sent: [], drops: 0 },
    { name: 'a fresh token is sent once', tokens: ['b', 'b'], sent: ['b'], drops: 0 },
    { name: 'no token any more is a drop', tokens: [''], sent: [], drops: 1 },
  ])('$name', async ({ tokens, sent, drops }) => {
    const out: string[] = []
    let dropped = 0
    const tick = renewer(
      async () => tokens.shift() ?? 'a',
      async (token) => {
        out.push(token)
      },
      'a',
      () => {
        dropped++
      }
    )
    for (let i = 0; i < 2; i++) await tick()
    expect(out).toEqual(sent)
    expect(dropped).toBe(drops)
  })

  test('a refused renewal is a drop', async () => {
    let dropped = 0
    const tick = renewer(
      async () => 'b',
      async () => {
        throw new Error('refused')
      },
      'a',
      () => {
        dropped++
      }
    )
    await tick()
    expect(dropped).toBe(1)
  })
})

describe('Supervisor.nudge', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  test.each([
    { name: 'an open link ignores it', drop: false, extra: 0 },
    { name: 'a down link tries at once', drop: true, extra: 1 },
  ])('$name', async ({ drop, extra }) => {
    const h = harness([true, true])
    await h.supervisor.start()
    if (drop) h.supervisor.dropped()
    await h.supervisor.nudge()
    expect(h.attempts()).toBe(1 + extra)
  })
})
