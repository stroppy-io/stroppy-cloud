// The language server's link is kept up by the editor, not by the user: a
// dropped socket (a server restart, a network blip, a sleeping laptop) is
// reconnected quietly with a growing, jittered pause, and only a link that
// stays down for the whole window is shown as needing the user.

export type LinkState = 'connecting' | 'open' | 'reconnecting' | 'closed'

export const RECONNECT = {
  // The first pause after a drop.
  firstDelayMs: 500,
  // The longest pause between two attempts.
  maxDelayMs: 10_000,
  // How long a link may stay down before the editor asks the user.
  giveUpAfterMs: 60_000,
} as const

// RENEW_SESSION hands the open session a fresh token of the same user
// (pipelines/pack/lsp RenewRequest): the browser's token lives minutes,
// the session lives as long as the editor.
export const RENEW_SESSION = 'stroppy/renewSession'

// RENEW_EVERY_MS is how often the editor looks at its token; a token that
// changed since the last one sent goes to the session.
export const RENEW_EVERY_MS = 30_000

// renewer is one look at the token: a token other than the last one sent
// goes to the session; a refused renewal (the server ends the session) or
// an empty token (no sign-in any more) is a drop.
export function renewer(
  token: () => Promise<string>,
  send: (token: string) => Promise<void>,
  first: string,
  dropped: () => void
): () => Promise<void> {
  let sent = first
  return async () => {
    const fresh = await token()
    if (fresh === sent) return
    if (fresh === '') return dropped()
    sent = fresh
    await send(fresh).catch(dropped)
  }
}

export class Supervisor {
  private state: LinkState = 'connecting'
  private timer: ReturnType<typeof setTimeout> | undefined
  private failures = 0
  private downSince = 0
  private busy = false
  private disposed = false

  constructor(
    // connect opens a new link: true when it is up.
    private readonly connect: () => Promise<boolean>,
    private readonly listener: (state: LinkState) => void,
    private readonly random: () => number = Math.random
  ) {}

  // nudge is the browser's hint that a down link may come up now (back
  // online, the tab shown again); an open link ignores it.
  nudge(): Promise<void> {
    if (this.state === 'open' || this.state === 'connecting') return Promise.resolve()
    return this.retryNow()
  }

  // start opens the first link.
  start(): Promise<void> {
    this.onState('connecting')
    this.downSince = Date.now()
    return this.attempt()
  }

  // dropped hears a link that went down: the next attempt comes after a
  // pause, and the user sees a quiet "reconnecting".
  dropped(): void {
    if (this.disposed || this.busy || this.timer !== undefined) return
    this.downSince = Date.now()
    this.failures = 0
    this.onState('reconnecting')
    this.schedule()
  }

  // retryNow is the user's or the browser's nudge (Reconnect, back online,
  // the tab shown again): a fresh round starts at once.
  retryNow(): Promise<void> {
    if (this.disposed || this.busy) return Promise.resolve()
    this.clear()
    this.failures = 0
    this.downSince = Date.now()
    this.onState('reconnecting')
    return this.attempt()
  }

  dispose(): void {
    this.disposed = true
    this.clear()
  }

  private onState(state: LinkState): void {
    this.state = state
    this.listener(state)
  }

  private async attempt(): Promise<void> {
    this.timer = undefined
    this.busy = true
    const opened = await this.connect().catch(() => false)
    this.busy = false
    if (this.disposed) return
    if (opened) {
      this.failures = 0
      this.onState('open')
      return
    }
    this.failures++
    if (Date.now() - this.downSince >= RECONNECT.giveUpAfterMs) {
      this.onState('closed')
      return
    }
    this.schedule()
  }

  private schedule(): void {
    const growth = RECONNECT.firstDelayMs * 2 ** this.failures
    const delay = Math.min(RECONNECT.maxDelayMs, growth) * (0.5 + this.random() / 2)
    this.timer = setTimeout(() => void this.attempt(), delay)
  }

  private clear(): void {
    if (this.timer !== undefined) clearTimeout(this.timer)
    this.timer = undefined
  }
}
