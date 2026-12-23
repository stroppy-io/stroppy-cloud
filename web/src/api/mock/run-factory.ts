import type { Run, Schemas } from '@api/types'
import { buildLive, buildRun, type RunSpec, runName } from './seed'
import { getSimulation } from './simulation'
import type { MockStore, RunLive, TenantData } from './store'
import { uuid } from './util'

// Admits a package run to the queue of a tenant: from a pinned test address
// and its inputs (an example launched as it is).
export function launchPackRun(
  store: MockStore,
  slug: string,
  t: TenantData,
  testAddress: string,
  inputs: Record<string, unknown> = {}
): Schemas['PackRunReceipt'] {
  const spec: RunSpec = {
    id: uuid(),
    test: testAddress,
    inputs,
    status: 'pending',
    phase: 'queued',
    startedMinAgo: 0,
    durationMin: 0,
    author: { id: store.me.id, display_name: store.me.display_name },
    providerId: t.providers.find((p) => p.status === 'ready')?.id ?? t.providers[0]?.id ?? '',
  }
  const run: Run = buildRun(spec)
  run.started_at = null
  run.summary = { ...run.summary, progress_pct: 0 }
  const live: RunLive = buildLive(run, spec, Date.now() % 10_000)
  live.overview.source = 'live'
  live.events = []
  live.logs = []
  live.metrics = {}
  for (const m of live.overview.machines) {
    m.status = 'pending'
    m.presence = 'offline'
  }
  for (const c of live.overview.components) c.status = 'pending'
  t.runs.unshift(run)
  t.runLive[run.id] = live
  store.audit(slug, 'run.launch', { kind: 'run', id: run.id, name: runName(run) })
  // pending → running after a short queue delay
  window.setTimeout(() => getSimulation(store).startRun(slug, run), 2500)
  return { id: run.id, closure_sha256: run.pack?.closure_sha256 ?? 'sha256:mock' }
}
