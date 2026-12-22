import type { Run, RunEvent, RunPhase } from '@api/types'
import { testOf } from './seed'
import type { MockStore, RunLive } from './store'
import { treeOf } from './tree'
import { durationStr, iso, rng } from './util'

// Drives running runs through their phases and package steps in
// (accelerated) real time and publishes topic events for the mock
// WebSocket. One tick per second.
const PHASES: RunPhase[] = ['provisioning', 'deploying', 'workload', 'collecting', 'teardown']
const PHASE_SECONDS: Record<string, number> = {
  provisioning: 25,
  deploying: 20,
  workload: 45,
  collecting: 12,
  teardown: 15,
}
const LOG_LINES = [
  'agent: metrics batch published',
  'agent: connection health check passed',
  'stroppy: step running',
  'stroppy: workload workers healthy',
  'agent: service health check passed',
  'agent: topology state synchronized',
  'agent: heartbeat ok',
  'agent: telemetry buffer flushed',
]

type Listener = (payload: unknown, cursor?: string) => void

class Simulation {
  private listeners = new Map<string, Set<Listener>>()
  private timer: number | undefined
  private rand = rng(42)

  constructor(private store: MockStore) {}

  start(): void {
    if (this.timer !== undefined) return
    this.timer = window.setInterval(() => this.tick(), 1000)
  }

  subscribe(topic: string, cb: Listener): () => void {
    let set = this.listeners.get(topic)
    if (!set) {
      set = new Set()
      this.listeners.set(topic, set)
    }
    set.add(cb)
    return () => {
      set?.delete(cb)
    }
  }

  emit(topic: string, payload: unknown, cursor?: string): void {
    for (const cb of this.listeners.get(topic) ?? []) cb(payload, cursor)
  }

  // Called by handlers when a run leaves the queue.
  startRun(slug: string, run: Run): void {
    const t = this.store.tenants[slug]
    if (!t) return
    const live = t.runLive[run.id]
    if (!live) return
    run.status = 'running'
    run.phase = 'provisioning'
    run.started_at = iso()
    live.phaseIndex = 0
    live.stepIndex = 0
    live.phaseStartedAt = Date.now()
    live.overview.status = 'running'
    live.overview.phase = 'provisioning'
    live.overview.source = 'live'
    for (const p of live.overview.phases) {
      p.status = p.id === 'provisioning' ? 'running' : 'pending'
      p.started_at = p.id === 'provisioning' ? iso() : null
      p.finished_at = null
    }
    this.pushEvent(run, live, 'run-started', 'Run started')
    this.pushEvent(run, live, 'phase.started', 'Provisioning started', 'provisioning')
    this.publishRun(slug, run, live)
  }

  cancelRun(slug: string, run: Run): void {
    const t = this.store.tenants[slug]
    const live = t?.runLive[run.id]
    if (!t || !live) return
    run.status = 'cancelling'
    run.status_reason = `cancelled by ${this.store.me.display_name}`
    live.overview.status = 'cancelling'
    this.publishRun(slug, run, live)
    // finish teardown quickly
    window.setTimeout(() => this.finish(slug, run, live, 'cancelled'), 4000)
  }

  private tick(): void {
    for (const [slug, t] of Object.entries(this.store.tenants)) {
      for (const run of t.runs) {
        if (run.status !== 'running') continue
        const live = t.runLive[run.id]
        if (!live) continue
        this.advance(slug, run, live)
      }
    }
  }

  private advance(slug: string, run: Run, live: RunLive): void {
    const nowMs = Date.now()
    const phase = PHASES[live.phaseIndex]
    if (!phase) return
    const elapsed = (nowMs - live.phaseStartedAt) / 1000
    const total = PHASE_SECONDS[phase]
    const pct = Math.min(
      99,
      Math.round(((live.phaseIndex + Math.min(1, elapsed / total)) / PHASES.length) * 100)
    )
    run.summary = { ...run.summary, progress_pct: pct }
    live.overview.progress_pct = pct
    live.overview.observed_at = iso(nowMs)

    if (phase === 'provisioning') {
      const readyCount = Math.floor((elapsed / total) * live.overview.machines.length)
      live.overview.machines.forEach((m, i) => {
        const was = m.status
        m.status = i < readyCount ? 'ready' : 'creating'
        m.presence = i < readyCount ? 'online' : 'offline'
        if (was !== 'ready' && m.status === 'ready')
          this.pushEvent(run, live, 'machine.ready', `Machine ${m.name} ready`, m.name, 'ready')
      })
      live.overview.pending_activity = {
        activity: 'crossplane.wait_ready',
        attempt: 1,
        since: iso(live.phaseStartedAt),
      }
    } else if (phase === 'deploying') {
      live.overview.pending_activity = undefined
      const readyCount = Math.floor((elapsed / total) * live.overview.components.length)
      live.overview.components.forEach((c, i) => {
        const was = c.status
        c.status = i < readyCount ? 'ready' : 'creating'
        if (was !== 'ready' && c.status === 'ready')
          this.pushEvent(run, live, 'container.ready', `${c.id} healthy`, c.id, 'ready')
      })
    } else if (phase === 'workload') {
      // The current package step carries a measured ratio and, from it, the
      // summary the lists show.
      const { test } = testOf(run.pack?.test ?? '')
      const step = test.steps[Math.min(live.stepIndex, test.steps.length - 1)]
      if (step) {
        const ratio = Math.min(1, elapsed / total)
        run.summary = {
          ...run.summary,
          pack_step: { key: step.key, started_at: iso(live.phaseStartedAt), ratio },
          phase_progress_pct: Math.round(ratio * 100),
        }
      }
      // live metrics: a host sample and a workload sample every tick
      const sample = (key: string, v: number) => {
        live.metrics[key] ??= []
        const arr = live.metrics[key]
        arr.push([nowMs, v])
        if (arr.length > 4200) arr.shift()
      }
      sample('node_cpu_usage', 55 + 25 * Math.abs(Math.sin(elapsed / 11)) + this.rand() * 4)
      sample('node_load1', 1.5 + Math.abs(Math.sin(elapsed / 8)))
      sample('workload_ops', 900 + 300 * Math.abs(Math.sin(elapsed / 9)))
    }

    // log lines every tick
    const machines = live.overview.machines
    const n = 1 + Math.floor(this.rand() * 3)
    const newLines = []
    for (let i = 0; i < n; i++) {
      const m = machines[Math.floor(this.rand() * machines.length)]
      const msg = LOG_LINES[Math.floor(this.rand() * LOG_LINES.length)]
      const line = {
        time: iso(nowMs),
        seq: ++live.seq,
        message: msg,
        level: (msg.startsWith('ERROR') ? 'error' : msg.startsWith('WARNING') ? 'warn' : 'info') as
          | 'error'
          | 'warn'
          | 'info',
        stream: 'stdout',
        role: m?.role,
        machine: m?.name,
        container: m?.role === 'runner' ? 'stroppy' : m?.role,
        phase,
      }
      live.logs.push(line)
      newLines.push(line)
    }
    if (live.logs.length > 5000) live.logs.splice(0, live.logs.length - 5000)
    this.emit(`run.logs/${run.id}`, { data: newLines }, String(live.seq))

    if (elapsed >= total) {
      // phase finished; the package moves to its next step
      const p = live.overview.phases.find((x) => x.id === phase)
      if (p) {
        p.status = 'completed'
        p.finished_at = iso(nowMs)
      }
      this.pushEvent(run, live, 'phase.finished', `${phase} finished`, phase, 'completed')
      if (phase === 'workload') live.stepIndex += 1
      live.phaseIndex += 1
      live.phaseStartedAt = nowMs
      const next = PHASES[live.phaseIndex]
      if (!next) {
        this.finish(slug, run, live, 'completed')
        return
      }
      run.phase = next
      live.overview.phase = next
      const np = live.overview.phases.find((x) => x.id === next)
      if (np) {
        np.status = 'running'
        np.started_at = iso(nowMs)
      }
      this.pushEvent(run, live, 'phase.started', `${next} started`, next, 'running')
    }
    this.publishRun(slug, run, live)
  }

  private finish(
    slug: string,
    run: Run,
    live: RunLive,
    status: 'completed' | 'failed' | 'cancelled'
  ): void {
    if (!this.store.tenants[slug]) return
    const nowMs = Date.now()
    run.status = status
    run.phase = status === 'completed' ? 'done' : run.phase
    run.finished_at = iso(nowMs)
    run.duration = durationStr(nowMs - new Date(run.started_at ?? run.created_at).getTime())
    const { pack_step: _current, ...summary } = run.summary ?? {}
    run.summary = { ...summary, progress_pct: 100 }
    live.overview.status = status
    live.overview.phase = run.phase
    live.overview.progress_pct = 100
    live.overview.source = 'persisted'
    for (const p of live.overview.phases) {
      if (p.status === 'running') {
        p.status = status === 'completed' ? 'completed' : status
        p.finished_at = iso(nowMs)
      } else if (p.status === 'pending') p.status = 'skipped'
    }
    this.pushEvent(
      run,
      live,
      status === 'completed'
        ? 'run-completed'
        : status === 'cancelled'
          ? 'run-cancelled'
          : 'run-failed',
      `Run ${status}`,
      undefined,
      status,
      run.status_reason
    )
    this.publishRun(slug, run, live)
  }

  private pushEvent(
    run: Run,
    live: RunLive,
    kind: RunEvent['kind'],
    title: string,
    subject?: string,
    status?: string,
    error?: string
  ): void {
    const ev: RunEvent = {
      id: `${run.id}-e${live.events.length + 1}`,
      at: iso(),
      kind,
      title,
      subject,
      status,
      error,
    }
    live.events.push(ev)
    this.emit(`run.events/${run.id}`, { data: [ev] }, String(live.events.length))
  }

  private publishRun(slug: string, run: Run, live: RunLive): void {
    this.emit(`run/${run.id}`, run)
    this.emit(`run.overview/${run.id}`, live.overview)
    this.emit(`run.tree/${run.id}`, treeOf(run, live))
    this.emit(`tenant.runs/${slug}`, { data: [run] })
  }
}

let instance: Simulation | undefined
export function getSimulation(store: MockStore): Simulation {
  if (!instance) {
    instance = new Simulation(store)
    instance.start()
  }
  return instance
}
export type { Simulation }
