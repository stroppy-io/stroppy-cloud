import type { Comparison, Run, Share } from '@api/types'
import { noContent, notFound, problem, route } from '../router'
import { launchPackRun } from '../run-factory'
import { sortRuns } from '../run-sort'
import { measuresOf, testOf } from '../seed'
import { getSimulation } from '../simulation'
import { facet, iso, matchesSearch, multi, paginate, parseListQuery, uuid } from '../util'

type LibraryRun = Run

function filterRuns(runs: LibraryRun[], q: URLSearchParams, favorites: Set<string>): LibraryRun[] {
  const status = multi(q, 'status')
  const provider = multi(q, 'provider_profile')
  const trigger = multi(q, 'trigger')
  const packTest = q.get('pack_test')
  const createdBefore = q.get('created_before')
  const presetId = q.get('preset_id')
  const matrixRunId = q.get('matrix_run_id')
  const author = q.get('author')
  const labels = q.get('labels')
  const search = q.get('search')
  const favOnly = q.get('favorites') === 'true'
  const kept = q.get('stand_kept')
  const startedAfter = q.get('started_after')
  const startedBefore = q.get('started_before')
  return runs.filter((r) => {
    if (status.length && !status.includes(r.status)) return false
    if (provider.length && !provider.includes(r.snapshot.provider_profile.id)) return false
    if (trigger.length && !trigger.includes(r.trigger)) return false
    if (packTest && r.pack?.test !== packTest) return false
    if (createdBefore && Date.parse(r.created_at) >= Date.parse(createdBefore)) return false
    if (presetId && r.trigger_ref?.schedule_id !== presetId) return false
    if (matrixRunId && r.trigger_ref?.parent_run_id !== matrixRunId) return false
    if (author && r.author.id !== author && r.author.display_name !== author) return false
    if (favOnly && !favorites.has(`run:${r.id}`)) return false
    if (kept === 'true' && !r.stand_kept) return false
    if (startedAfter && (r.started_at ?? '') < startedAfter) return false
    if (startedBefore && (r.started_at ?? '') > startedBefore) return false
    if (labels) {
      for (const pair of labels.split(',')) {
        const [k, v] = pair.split('=')
        if (!r.labels || !(k in r.labels) || (v !== undefined && r.labels[k] !== v)) return false
      }
    }
    if (
      !matchesSearch(
        `${r.name} ${r.pack?.test ?? ''} ${r.author.display_name ?? ''}`,
        search ?? undefined
      )
    )
      return false
    return true
  })
}

route('GET', '/api/v1/t/:slug/runs', ({ store, params, query }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const lq = parseListQuery(query, 'default')
  const items = sortRuns(filterRuns(t.runs, query, t.favorites), lq.sort, lq.order, (r) =>
    t.favorites.has(`run:${r.id}`)
  ).map((r) => ({
    ...r,
    is_favorite: t.favorites.has(`run:${r.id}`),
  }))
  return { json: paginate(items, lq) }
})

route('GET', '/api/v1/t/:slug/runs:facets', ({ store, params, query }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const runs = filterRuns(t.runs, query, t.favorites)
  return {
    json: {
      data: [
        facet(
          'status',
          runs.map((r) => r.status)
        ),
        facet(
          'provider_profile',
          runs.map((r) => r.snapshot.provider_profile.id)
        ),
        facet(
          'trigger',
          runs.map((r) => r.trigger)
        ),
        facet(
          'author',
          runs.map((r) => r.author.display_name)
        ),
        facet(
          'labels',
          runs.flatMap((r) => Object.entries(r.labels ?? {}).map(([k, v]) => `${k}=${v}`))
        ),
      ],
    },
  }
})

function getRun(
  store: Parameters<Parameters<typeof route>[2]>[0]['store'],
  slug: string,
  id: string
) {
  const t = store.tenant(slug)
  const run = t?.runs.find((r) => r.id === id)
  return { t, run, live: t?.runLive[id] }
}

route('GET', '/api/v1/t/:slug/runs/:id', ({ store, params }) => {
  const { t, run } = getRun(store, params.slug, params.id)
  if (!t || !run) return notFound('run')
  return {
    json: {
      ...run,
      is_favorite: t.favorites.has(`run:${run.id}`),
      shares: t.shares
        .filter((s) => s.target.kind === 'run' && s.target.id === run.id && s.active)
        .map((s) => ({ id: s.id, name: s.title })),
    },
  }
})

route('PATCH', '/api/v1/t/:slug/runs/:id', ({ store, params, body }) => {
  const { t, run } = getRun(store, params.slug, params.id)
  if (!t || !run) return notFound('run')
  const b = body as {
    name?: string
    notes?: string
    labels?: Record<string, string>
    rating?: LibraryRun['rating']
  }
  if (b.name !== undefined) {
    if (!b.name.trim())
      return problem(400, 'validation_failed', 'name required', {
        validation: {
          errors: [
            { path: 'name', code: 'REQUIRED', severity: 'ERROR', message: 'Name cannot be empty' },
          ],
        },
      })
    run.name = b.name.trim()
  }
  if (b.notes !== undefined) run.notes = b.notes
  if (b.labels !== undefined) run.labels = b.labels
  if (b.rating !== undefined) run.rating = { ...run.rating, ...b.rating }
  return { json: run }
})

route('DELETE', '/api/v1/t/:slug/runs/:id', ({ store, params }) => {
  const { t, run } = getRun(store, params.slug, params.id)
  if (!t || !run) return notFound('run')
  if (run.status === 'running' || run.status === 'pending' || run.status === 'cancelling')
    return problem(409, 'run_not_terminal', 'Cancel the run before deleting it.')
  t.runs = t.runs.filter((r) => r.id !== run.id)
  delete t.runLive[run.id]
  store.audit(params.slug, 'run.delete', { kind: 'run', id: run.id, name: run.name })
  return noContent()
})

route('GET', '/api/v1/t/:slug/runs/:id/overview', ({ store, params }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  return { json: { ...live.overview, observed_at: iso() } }
})

route('GET', '/api/v1/t/:slug/runs/:id/tree', ({ store, params }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  const machines = live.overview.machines.map((m) => ({
    ref: `machine/${m.name}`,
    kind: 'Machine',
    phase: m.status,
    labels: { role: m.role, vcpu: String(m.vcpu ?? '') },
    children: [
      { ref: `agent/${m.agent_id}`, kind: 'Agent', phase: m.presence },
      ...live.overview.components
        .filter((c) => c.machine === m.name)
        .map((c) => ({
          ref: `container/${c.id}`,
          kind: 'Container',
          phase: c.status,
          labels: { image: c.image ?? '' },
        })),
    ],
  }))
  return {
    json: {
      ref: `run/${run.id}`,
      kind: 'Run',
      phase: run.status,
      labels: { pipeline: 'stroppy-run', revision: 'a1b2c3d' },
      keep_until: run.keep_until,
      children: [
        {
          ref: 'stand/main',
          kind: 'Stand',
          phase: run.stand_kept ? 'kept' : run.status,
          children: machines,
        },
        {
          ref: 'artifacts',
          kind: 'ArtifactStore',
          children: ['art-logs', 'art-report'].map((a) => ({
            ref: `artifact/${a}`,
            kind: 'Artifact',
          })),
        },
      ],
    },
  }
})

route('GET', '/api/v1/t/:slug/runs/:id/events', ({ store, params, query }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  const after = query.get('after')
  const limit = Number(query.get('limit') ?? 200)
  let items = live.events
  if (after) {
    const idx = items.findIndex((e) => e.id === after)
    items = idx >= 0 ? items.slice(idx + 1) : items
  }
  return {
    json: {
      data: items.slice(0, limit),
      meta: {
        next_cursor: items.length > limit ? items[limit - 1].id : null,
        has_more: items.length > limit,
      },
    },
  }
})

route('GET', '/api/v1/t/:slug/runs/:id/logs', ({ store, params, query }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  const role = multi(query, 'role')
  const machine = multi(query, 'machine')
  const container = multi(query, 'container')
  const stream = multi(query, 'stream')
  const phase = multi(query, 'phase')
  const level = multi(query, 'level')
  const segment = query.get('segment')
  const q = query.get('q')
  const start = query.get('start')
  const end = query.get('end')
  const limit = Math.min(1000, Number(query.get('limit') ?? 200))
  const cursor = query.get('cursor')
  const direction = query.get('direction') ?? 'older'
  let lines = live.logs.filter(
    (l) =>
      (!role.length || role.includes(l.role ?? '')) &&
      (!machine.length || machine.includes(l.machine ?? '')) &&
      (!container.length || container.includes(l.container ?? '')) &&
      (!stream.length || stream.includes(l.stream ?? '')) &&
      (!phase.length || phase.includes(l.phase ?? '')) &&
      (!level.length || level.includes(l.level ?? '')) &&
      (!segment || l.segment === segment) &&
      (!q || l.message.toLowerCase().includes(q.toLowerCase())) &&
      (!start || l.time >= start) &&
      (!end || l.time <= end)
  )
  if (cursor) {
    const c = Number(cursor)
    lines =
      direction === 'newer'
        ? lines.filter((l) => (l.seq ?? 0) > c)
        : lines.filter((l) => (l.seq ?? 0) < c)
  }
  const page = direction === 'newer' ? lines.slice(0, limit) : lines.slice(-limit)
  return {
    json: {
      data: page,
      older: page.length && lines.length > limit ? String(page[0].seq) : null,
      newer: page.length ? String(page[page.length - 1].seq) : null,
      truncated: lines.length > limit,
    },
  }
})

route('GET', '/api/v1/t/:slug/runs/:id/logs:facets', ({ store, params }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  return {
    json: {
      data: [
        facet(
          'role',
          live.logs.map((l) => l.role)
        ),
        facet(
          'machine',
          live.logs.map((l) => l.machine)
        ),
        facet(
          'container',
          live.logs.map((l) => l.container)
        ),
        facet(
          'stream',
          live.logs.map((l) => l.stream)
        ),
        facet(
          'phase',
          live.logs.map((l) => l.phase)
        ),
        facet(
          'level',
          live.logs.map((l) => l.level)
        ),
      ],
    },
  }
})

route('POST', '/api/v1/t/:slug/runs/:id/logs:raw', ({ store, params, body }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  const b = body as { query: string; limit?: number }
  if (!b?.query?.trim())
    return problem(400, 'validation_failed', 'query required', {
      validation: {
        errors: [
          {
            path: 'query',
            code: 'REQUIRED',
            severity: 'ERROR',
            message: 'Enter a LogsQL query, e.g. `_msg:ERROR`',
          },
        ],
      },
    })
  const m = b.query.match(/_msg:"?([^"\s]+)"?/)
  const needle = m?.[1]?.toLowerCase()
  const data = live.logs
    .filter((l) => !needle || l.message.toLowerCase().includes(needle))
    .slice(-(b.limit ?? 200))
  return { json: { data, older: null, newer: null, truncated: false } }
})

interface RawSeries {
  key: string
  points: number[][]
}

function metricsFor(
  live: NonNullable<ReturnType<typeof getRun>['live']>,
  query: URLSearchParams
): { window: { start: string; end: string }; series: RawSeries[] } {
  const keys = multi(query, 'keys')
  const start = query.get('start')
  const end = query.get('end')
  const startMs = start ? new Date(start).getTime() : undefined
  const endMs = end ? new Date(end).getTime() : undefined
  const series = Object.entries(live.metrics)
    .filter(([k]) => !keys.length || keys.includes(k))
    .map(([key, pts]) => {
      const points = pts.filter(
        ([t]) => (startMs === undefined || t >= startMs) && (endMs === undefined || t <= endMs)
      )
      const vals = points.map(([, v]) => v)
      const sorted = [...vals].sort((a, b) => a - b)
      return {
        key,
        points,
        aggregates: vals.length
          ? {
              avg: vals.reduce((a, b) => a + b, 0) / vals.length,
              min: sorted[0],
              max: sorted[sorted.length - 1],
              last: vals[vals.length - 1],
              p95: sorted[Math.floor(sorted.length * 0.95)],
            }
          : undefined,
      }
    })
  const all = series.flatMap((s) => s.points.map(([t]) => t))
  return {
    window: {
      start: iso(all.length ? Math.min(...all) : Date.now() - 60_000),
      end: iso(all.length ? Math.max(...all) : Date.now()),
    },
    series,
  }
}

route('POST', '/api/v1/t/:slug/runs/:id/metrics:raw', ({ store, params, body }) => {
  const { run, live } = getRun(store, params.slug, params.id)
  if (!run || !live) return notFound('run')
  const b = body as { query: string; start: string; end: string }
  if (!b?.query?.trim())
    return problem(400, 'validation_failed', 'query required', {
      validation: {
        errors: [
          {
            path: 'query',
            code: 'REQUIRED',
            severity: 'ERROR',
            message: 'Enter a PromQL expression, e.g. `rate(node_cpu_seconds_total[1m])`',
          },
        ],
      },
    })
  const key = Object.keys(live.metrics).find((k) => b.query.includes(k)) ?? 'node_cpu_usage'
  const q = new URLSearchParams({ keys: key, start: b.start, end: b.end })
  const { series } = metricsFor(live, q)
  return {
    json: {
      status: 'success',
      data: {
        resultType: 'matrix',
        result: series.map((row) => ({
          metric: { __name__: row.key },
          values: row.points.map(([ms, value]) => [ms / 1000, String(value)]),
        })),
      },
    },
  }
})

route('POST', '/api/v1/t/:slug/runs/:id/grafana-session', ({ store, params }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  const from = run.started_at ? new Date(run.started_at).getTime() : Date.now() - 3600_000
  const to = run.finished_at ? new Date(run.finished_at).getTime() : Date.now()
  const qs = `?orgId=1&from=${from}&to=${to}&var-run=${run.id}&kiosk`
  return {
    json: {
      expires_at: iso(Date.now() + 3600_000),
      dashboards: [
        { id: 'stroppy-run', title: 'Run overview', url: `/grafana/d/stroppy-run/run${qs}` },
        {
          id: 'node',
          title: 'Node exporter',
          url: `/grafana/d/stroppy-node/node${qs}`,
          per_machine: true,
        },
      ],
    },
  }
})

route('GET', '/api/v1/t/:slug/runs/:id/artifacts', ({ store, params }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  const items = ['art-report', 'art-logs'].map((id) =>
    id === 'art-report'
      ? {
          id,
          name: 'report.html',
          kind: 'report',
          content_type: 'text/html',
          size_bytes: 412_991,
          created_at: run.finished_at ?? undefined,
        }
      : {
          id,
          name: 'logs-bundle.tar.gz',
          kind: 'log_bundle',
          content_type: 'application/gzip',
          size_bytes: 5_120_000,
          created_at: run.finished_at ?? undefined,
        }
  )
  return { json: { data: items } }
})

route('GET', '/api/v1/t/:slug/runs/:id/artifacts/:artifactId', ({ store, params }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  if (params.artifactId.includes('-netdiag-'))
    return {
      text: `# network snapshot of ${params.artifactId.split('-netdiag-').pop()}\n\n$ ip route\ndefault via 10.130.0.1 dev eth0\n10.130.0.0/28 dev eth0 proto kernel scope link src 10.130.0.10\n\n$ ss -tn state syn-sent\nRecv-Q Send-Q Local Address:Port Peer Address:Port\n0      1      10.130.0.20:41532  10.130.0.10:5432\n`,
    }
  return {
    json: { url: `/mock/artifacts/${params.artifactId}`, expires_at: iso(Date.now() + 600_000) },
  }
})

route('GET', '/api/v1/t/:slug/runs/:id/export', ({ store, params, query }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  const format = query.get('format') ?? 'json'
  if (format === 'json') return { json: run }
  const md = `# ${run.name}\n\n- status: ${run.status}\n- test: ${run.pack?.test ?? '—'}\n- started: ${run.started_at ?? '—'}\n- duration: ${run.duration ?? '—'}\n`
  return { json: { format, content: md } }
})

route('POST', '/api/v1/t/:slug/runs/:id:cancel', ({ store, params }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  if (run.status !== 'running' && run.status !== 'pending')
    return problem(409, 'run_not_cancellable', `Run is ${run.status}`)
  if (run.status === 'pending') {
    run.status = 'cancelled'
    run.status_reason = 'cancelled before start'
    run.finished_at = iso()
  } else getSimulation(store).cancelRun(params.slug, run)
  store.audit(params.slug, 'run.cancel', { kind: 'run', id: run.id, name: run.name })
  return { json: run }
})

route('POST', '/api/v1/t/:slug/runs/:id:keep-extend', ({ store, params, body }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  const d = (body as { duration?: string })?.duration
  const m = d?.match(/^(\d+)(h|m)$/)
  if (!m)
    return problem(400, 'validation_failed', 'duration like 2h or 30m', {
      validation: {
        errors: [
          {
            path: 'duration',
            code: 'FORMAT',
            severity: 'ERROR',
            message: 'Use a Go duration such as 30m or 2h',
          },
        ],
      },
    })
  const ms = Number(m[1]) * (m[2] === 'h' ? 3600_000 : 60_000)
  run.stand_kept = true
  run.keep_until = iso(
    Math.max(Date.now(), run.keep_until ? new Date(run.keep_until).getTime() : 0) + ms
  )
  return { json: run }
})

route('POST', '/api/v1/t/:slug/runs/:id:keep-release', ({ store, params }) => {
  const { run } = getRun(store, params.slug, params.id)
  if (!run) return notFound('run')
  run.stand_kept = false
  run.keep_until = null
  return { json: run }
})

export function createShare(
  t: NonNullable<ReturnType<typeof getRun>['t']>,
  store: Parameters<Parameters<typeof route>[2]>[0]['store'],
  target: Share['target'],
  body: { ttl?: string; scope?: Share['scope']; title?: string }
): Share {
  const token = `shr_${Math.random().toString(36).slice(2, 8)}`
  const ttlMs = body.ttl
    ? Number(body.ttl.match(/^(\d+)/)?.[1] ?? 0) *
      (body.ttl.endsWith('d') ? 86400_000 : body.ttl.endsWith('h') ? 3600_000 : 60_000)
    : 0
  const share: Share = {
    id: uuid(),
    token,
    url: `/s/${token}`,
    target,
    scope: body.scope ?? 'overview',
    title: body.title,
    active: true,
    expires_at: ttlMs ? iso(Date.now() + ttlMs) : null,
    captured_at: iso(),
    view_count: 0,
    created_by: { id: store.me.id, display_name: store.me.display_name },
    created_at: iso(),
  }
  t.shares.unshift(share)
  return share
}

route('POST', '/api/v1/t/:slug/runs/:id:share', ({ store, params, body }) => {
  const { t, run } = getRun(store, params.slug, params.id)
  if (!t || !run) return notFound('run')
  const share = createShare(
    t,
    store,
    { kind: 'run', id: run.id, name: run.name },
    (body ?? {}) as { ttl?: string; scope?: Share['scope']; title?: string }
  )
  store.audit(params.slug, 'share.create', {
    kind: 'share',
    id: share.id,
    name: share.title ?? run.name,
  })
  return { status: 201, json: share }
})

export function buildComparison(
  t: NonNullable<ReturnType<typeof getRun>['t']>,
  store: Parameters<Parameters<typeof route>[2]>[0]['store'],
  runIds: string[],
  baseline?: string,
  deadband = 2
): Comparison | undefined {
  void store
  const runs = runIds
    .map((id) => t.runs.find((r) => r.id === id))
    .filter((r): r is LibraryRun => !!r && !!r.pack)
  if (runs.length < 2) return undefined
  const base = runs.find((r) => r.id === baseline) ?? runs[0]
  // The measures the pinned tests declare; the runs of one test compare by them.
  const { test } = testOf(base.pack?.test ?? '')
  const comparable = runs.filter((r) => r.pack?.test === base.pack?.test)
  const metrics = test.measures.map((def) => {
    const bv = measuresOf(base)[def.key]
    return {
      key: def.key,
      title: def.key,
      unit: def.unit,
      higher_is_better: def.better === 'higher',
      cells: comparable.map((r) => {
        const v = measuresOf(r)[def.key]
        if (v === undefined) return { run_id: r.id, present: false }
        if (r.id === base.id)
          return { run_id: r.id, present: true, value: v, verdict: 'baseline' as const }
        const diff = bv ? ((v - bv) / bv) * 100 : 0
        const better = def.better === 'higher' ? diff > deadband : diff < -deadband
        const worse = def.better === 'higher' ? diff < -deadband : diff > deadband
        return {
          run_id: r.id,
          present: true,
          value: v,
          diff_pct: Math.round(diff * 10) / 10,
          verdict: better ? ('better' as const) : worse ? ('worse' as const) : ('same' as const),
        }
      }),
    }
  })
  const columns = runs.map((r) => ({
    run_id: r.id,
    name: r.name,
    status: r.status,
    summary: r.summary,
    pack: r.pack,
    started_at: r.started_at ?? undefined,
    duration: r.duration ?? undefined,
    verdict: {
      better: metrics.filter((m) => m.cells.find((c) => c.run_id === r.id)?.verdict === 'better')
        .length,
      worse: metrics.filter((m) => m.cells.find((c) => c.run_id === r.id)?.verdict === 'worse')
        .length,
      same: metrics.filter((m) => m.cells.find((c) => c.run_id === r.id)?.verdict === 'same')
        .length,
      missing: metrics.filter((m) => !m.cells.find((c) => c.run_id === r.id)?.present).length,
    },
  }))
  const spec_diff: Comparison['spec_diff'] = {}
  for (const r of runs) {
    if (r.id === base.id) continue
    const changes: { path: string; op: 'add' | 'remove' | 'replace'; a?: unknown; b?: unknown }[] =
      []
    const bp = base.pack_spec?.inputs ?? {}
    const rp = r.pack_spec?.inputs ?? {}
    for (const k of new Set([...Object.keys(bp), ...Object.keys(rp)]))
      if (JSON.stringify(bp[k]) !== JSON.stringify(rp[k]))
        changes.push({
          path: `inputs.${k}`,
          op: bp[k] === undefined ? 'add' : rp[k] === undefined ? 'remove' : 'replace',
          a: bp[k],
          b: rp[k],
        })
    if (base.pack?.test !== r.pack?.test)
      changes.push({ path: 'package.test', op: 'replace', a: base.pack?.test, b: r.pack?.test })
    spec_diff[r.id] = { changes }
  }
  return { baseline_run_id: base.id, columns, metrics, spec_diff }
}

route('POST', '/api/v1/t/:slug/compare', ({ store, params, body }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const b = body as { run_ids: string[]; baseline_run_id?: string; deadband_pct?: number }
  if (!b?.run_ids || b.run_ids.length < 2 || b.run_ids.length > 16)
    return problem(400, 'validation_failed', 'pick 2..16 runs', {
      validation: {
        errors: [
          {
            path: 'run_ids',
            code: 'RANGE',
            severity: 'ERROR',
            message: 'Select between 2 and 16 runs',
          },
        ],
      },
    })
  const cmp = buildComparison(t, store, b.run_ids, b.baseline_run_id, b.deadband_pct)
  return cmp ? { json: cmp } : problem(404, 'not_found', 'some runs were not found')
})

route('POST', '/api/v1/t/:slug/compare:share', ({ store, params, body }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const b = body as {
    run_ids: string[]
    baseline_run_id?: string
    ttl?: string
    scope?: Share['scope']
    title?: string
  }
  const share = createShare(t, store, { kind: 'comparison', id: uuid(), run_ids: b.run_ids }, b)
  return { status: 201, json: share }
})

route('PUT', '/api/v1/t/:slug/favorites/:kind/:id', ({ store, params }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  t.favorites.add(`${params.kind}:${params.id}`)
  return noContent()
})

route('DELETE', '/api/v1/t/:slug/favorites/:kind/:id', ({ store, params }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  t.favorites.delete(`${params.kind}:${params.id}`)
  return noContent()
})

route('POST', '/api/v1/t/:slug/examples/:exampleId:quick-run', ({ store, params }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const ex = store.catalog.examples.find((e) => e.id === params.exampleId)
  if (!ex) return notFound('example')
  const receipt = launchPackRun(store, params.slug, t, ex.test, ex.inputs)
  return { status: 202, json: receipt }
})
