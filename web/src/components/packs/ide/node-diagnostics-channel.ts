// The browser's stand-in for node's diagnostics_channel: the workbench's
// terminal (xterm's ligature addon, pulled by the api's xterm addons)
// imports `channel` and `tracingChannel` from it. Vite's browser-external
// stub exports nothing under those names, so the bundle gets these no-ops
// (vite.config.ts aliases node:diagnostics_channel here).

type Listener = (...args: never[]) => void

const channel = {
  publish(): void {},
  subscribe(_listener: Listener): () => void {
    return () => {}
  },
  unsubscribe(_listener: Listener): void {},
  hasSubscribers: false,
}

// trace runs the traced function as it is: nothing is recorded.
function trace<T>(fn: (...args: never[]) => T, ...args: never[]): T {
  return fn(...args)
}

function tracingChannel(_name: string | symbol) {
  return {
    channel,
    tracePromise: trace,
    traceSync: trace,
    traceCallback: trace,
    start: (): void => {},
    end: (): void => {},
    asyncStart: (): void => {},
    asyncEnd: (): void => {},
    error: (): void => {},
  }
}

export { channel, tracingChannel }
