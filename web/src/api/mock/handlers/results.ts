import type {
  Comparison,
  PackRatingEntry,
  PublicRatedPack,
  Schemas,
  Share,
  SharedRun,
  TenantDashboard,
} from '@api/types'
import { type HandlerResult, listRoutes, noContent, notFound, problem, route } from '../router'
import { measuresOf, PACKS, testOf, timelineOf } from '../seed'
import type { MockStore, TenantData } from '../store'
import { iso, multi, paginate, parseListQuery } from '../util'
import { buildComparison } from './runs'

type ShareSnapshot = Schemas['ShareSnapshot']

const DAY = 86_400_000
const PERIOD_DAYS: Record<string, number> = { '7d': 7, '30d': 30, '90d': 90, '1y': 365 }

// ---------------------------------------------------------------------------------------------
// Package rating (tenant and public doors share one fixture source)
// ---------------------------------------------------------------------------------------------

interface RatingRun {
  run: Schemas['Run']
  tenant: TenantData
}

function completedRated(tenants: TenantData[], since: number, globalOnly: boolean): RatingRun[] {
  const out: RatingRun[] = []
  for (const t of tenants)
    for (const r of t.runs) {
      if (r.status !== 'completed' || !r.pack) continue
      if (globalOnly ? !r.rating?.global : !r.rating?.tenant) continue
      const at = new Date(r.finished_at ?? r.created_at).getTime()
      if (at < since) continue
      out.push({ run: r, tenant: t })
    }
  return out
}

function entryOf(
  rr: RatingRun,
  test: ReturnType<typeof testOf>['test'],
  rank: (typeof test)['ranks'][number],
  scope: 'tenant' | 'public',
  slug: string | undefined
): PackRatingEntry {
  const measures = measuresOf(rr.run)
  const value = measures[rank.measure] ?? 0
  const measure = test.measures.find((m) => m.key === rank.measure)
  const inputs = rr.run.pack_spec?.inputs ?? {}
  const compare: Record<string, string> = {}
  for (const key of rank.compareBy) compare[key] = String(inputs[key] ?? '')
  return {
    rank: 0,
    table_id: `${rr.run.pack?.test ?? ''}|${rank.key}`,
    partition: {},
    // As the server: the pinned release and the test's key inside it.
    pack: (rr.run.pack?.test ?? '').split('/').slice(0, -1).join('/'),
    test: test.key,
    key: rank.key,
    measure: rank.measure,
    aggregate: 'best',
    unit: measure?.unit ?? '',
    better: measure?.better ?? 'higher',
    value,
    median: value,
    runs: 1,
    last_run_at: rr.run.finished_at ?? rr.run.created_at,
    run_id: rr.run.id,
    run_at: rr.run.finished_at ?? rr.run.created_at,
    class: 'm',
    origin: 'provisioned',
    machines: [
      {
        count: 1,
        model: 'Intel Xeon Processor (Icelake)',
        vcpu: 8,
        ram_gb: 32,
        platform: 'standard-v3',
      },
      {
        count: 1,
        model: 'Intel Xeon Processor (Icelake)',
        vcpu: 8,
        ram_gb: 16,
        platform: 'standard-v3',
      },
    ],
    // The run's newest share opens as its public report, as the server does.
    share_token: scope === 'public' ? ratingShare(rr).token : undefined,
    provider: rr.tenant.providers.find((p) => p.id === rr.run.snapshot.provider_profile.id)?.name,
    labels: {},
    compare,
    tenant_name:
      scope === 'public'
        ? (rr.tenant.tenant.public_name ?? rr.tenant.tenant.name)
        : rr.tenant.tenant.slug === slug
          ? (rr.tenant.tenant.public_name ?? rr.tenant.tenant.name)
          : undefined,
  }
}

// The public report a global row opens, as the server makes it: the run's
// share, else a metrics share created on the author's behalf.
function ratingShare(rr: RatingRun): Share {
  const found = rr.tenant.shares.find(
    (sh) => sh.target.kind === 'run' && sh.target.id === rr.run.id
  )
  if (found) return found
  const now = new Date().toISOString()
  const created: Share = {
    id: `share-rating-${rr.run.id}`,
    token: `shr_rating_${rr.run.id}`,
    url: `/s/shr_rating_${rr.run.id}`,
    target: { kind: 'run', id: rr.run.id, name: rr.run.name },
    scope: 'metrics',
    title: rr.run.name,
    active: true,
    expires_at: null,
    captured_at: now,
    created_at: now,
  }
  rr.tenant.shares.push(created)
  return created
}

function ratingPage(
  store: MockStore,
  query: URLSearchParams,
  scope: 'tenant' | 'public',
  slug: string | undefined
): HandlerResult {
  const owner = query.get('owner') ?? 'stroppy'
  const name = query.get('name') ?? ''
  const pack = PACKS.find((p) => p.owner === owner && p.name === name)
  if (!pack) return notFound('pack')
  const period = query.get('period') ?? '30d'
  const since = PERIOD_DAYS[period] ? Date.now() - PERIOD_DAYS[period] * DAY : 0
  const origins = multi(query, 'origin')
  const testKey = query.get('test')
  const rankKey = query.get('rank')
  const tenants =
    scope === 'tenant' ? [store.tenant(slug ?? '')].filter((t) => !!t) : tenantsOf(store)
  const runs = completedRated(tenants as TenantData[], since, scope === 'public').filter((rr) => {
    const [line = '', key = ''] = (rr.run.pack?.test ?? '').split('/').slice(-2)
    void key
    const packOf = rr.run.pack?.test?.split('/')[1]?.split('@')[0]
    return packOf === pack.name && (!testKey || line === testKey)
  })
  const tables = new Map<string, PackRatingEntry[]>()
  for (const rr of runs) {
    const { test } = testOf(rr.run.pack?.test ?? '')
    const requested = origins.length === 0 || origins.every((o) => o === 'provisioned')
    if (!requested) continue
    for (const rank of test.ranks) {
      if (rankKey && rank.key !== rankKey) continue
      const entry = entryOf(rr, test, rank, scope, slug)
      const list = tables.get(entry.table_id)
      if (list) list.push(entry)
      else tables.set(entry.table_id, [entry])
    }
  }
  const data: PackRatingEntry[] = []
  for (const list of tables.values()) {
    const better = list[0]?.better === 'higher' ? -1 : 1
    list.sort((a, b) => (a.value - b.value) * better)
    list.forEach((e, i) => {
      e.rank = i + 1
    })
    data.push(...list)
  }
  const page = paginate(data, parseListQuery(query))
  return { json: page }
}

route('GET', '/api/v1/t/:slug/packs/rating', ({ store, params, query }) => {
  if (!store.tenant(params.slug)) return notFound('tenant')
  return ratingPage(store, query, 'tenant', params.slug)
})

route('GET', '/api/v1/public/packs/rating', ({ store, query }) => {
  if (!store.system.public_rating_enabled)
    return problem(404, 'public_rating_not_found', 'public rating is switched off')
  return ratingPage(store, query, 'public', undefined)
})

route('GET', '/api/v1/public/packs/rated', ({ store, query }) => {
  if (!store.system.public_rating_enabled)
    return problem(404, 'public_rating_not_found', 'public rating is switched off')
  const period = query.get('period') ?? '30d'
  const since = PERIOD_DAYS[period] ? Date.now() - PERIOD_DAYS[period] * DAY : 0
  const counts = new Map<string, number>()
  for (const rr of completedRated(tenantsOf(store), since, true)) {
    const name = rr.run.pack?.test.split('/')[1]?.split('@')[0] ?? ''
    if (name) counts.set(name, (counts.get(name) ?? 0) + 1)
  }
  const data: PublicRatedPack[] = [...counts]
    .map(([name, runs]) => ({ name, runs }))
    .sort((a, b) => b.runs - a.runs || a.name.localeCompare(b.name))
  return { json: { data } }
})

route('GET', '/api/v1/public/packs/texts', ({ store, query }) => {
  if (!store.system.public_rating_enabled)
    return problem(404, 'public_rating_not_found', 'public rating is switched off')
  const name = query.get('name') ?? ''
  const pack = PACKS.find((p) => p.name === name)
  if (!pack) return notFound('pack')
  return { json: { texts: pack.texts } }
})

function tenantsOf(store: MockStore): TenantData[] {
  return Object.values(store.tenants)
}

// ---------------------------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------------------------

route('GET', '/api/v1/t/:slug/dashboard', ({ store, params }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const week = Date.now() - 7 * DAY
  const inWeek = (r: Schemas['Run']) => new Date(r.finished_at ?? r.created_at).getTime() >= week
  const runs = t.runs
  const completed7 = runs.filter((r) => r.status === 'completed' && inWeek(r)).length
  const failed7 = runs.filter((r) => r.status === 'failed' && inWeek(r)).length
  const active = runs
    .filter((r) => r.status === 'running' || r.status === 'pending' || r.status === 'cancelling')
    .sort((a, b) => (b.started_at ?? b.created_at).localeCompare(a.started_at ?? a.created_at))
  const recent = runs
    .filter((r) => r.status === 'completed' || r.status === 'failed' || r.status === 'cancelled')
    .sort((a, b) => (b.finished_at ?? '').localeCompare(a.finished_at ?? ''))
    .slice(0, 8)
  const dashboard: TenantDashboard = {
    pipelines: { status: 'synced', pushed: 4, total: 4 },
    run_counts: {
      total: runs.length,
      pending: runs.filter((r) => r.status === 'pending').length,
      running: runs.filter((r) => r.status === 'running' || r.status === 'cancelling').length,
      completed: completed7,
      failed: failed7,
      cancelled: runs.filter((r) => r.status === 'cancelled' && inWeek(r)).length,
      kept_stands: runs.filter((r) => r.stand_kept).length,
    },
    success_rate:
      completed7 + failed7 > 0
        ? Math.round((completed7 / (completed7 + failed7)) * 1000) / 10
        : undefined,
    recent_runs: [...active, ...recent],
    upcoming: t.schedules
      .filter((s) => s.enabled && s.next_run_at)
      .sort((a, b) => (a.next_run_at ?? '').localeCompare(b.next_run_at ?? ''))
      .slice(0, 5),
    providers: t.providers,
  }
  return { json: dashboard }
})

// ---------------------------------------------------------------------------------------------
// Providers (read-only, only when no other handler module registered them)
// ---------------------------------------------------------------------------------------------

if (!listRoutes().includes('GET /api/v1/t/:slug/providers')) {
  route('GET', '/api/v1/t/:slug/providers', ({ store, params }) => {
    const t = store.tenant(params.slug)
    if (!t) return notFound('tenant')
    return { json: { data: t.providers } }
  })
}
if (!listRoutes().includes('GET /api/v1/t/:slug/providers/:id/quotas')) {
  route('GET', '/api/v1/t/:slug/providers/:id/quotas', ({ store, params }) => {
    const t = store.tenant(params.slug)
    if (!t) return notFound('tenant')
    const p = t.providers.find((x) => x.id === params.id)
    if (!p) return notFound('provider')
    return {
      json: t.quotas[p.id] ?? {
        observed_at: null,
        stale: true,
        unavailable_reason: 'quotas were never fetched for this profile',
        quotas: [],
      },
    }
  })
}

// ---------------------------------------------------------------------------------------------
// Shares (tenant side)
// ---------------------------------------------------------------------------------------------

function ttlToMs(ttl: string | undefined): number {
  if (!ttl) return 0
  const m = ttl.match(/^(\d+)(d|h|m)$/)
  if (!m) return 0
  const n = Number(m[1])
  return n * (m[2] === 'd' ? DAY : m[2] === 'h' ? 3_600_000 : 60_000)
}

function isExpired(s: Share): boolean {
  return !!s.expires_at && new Date(s.expires_at).getTime() < Date.now()
}

route('GET', '/api/v1/t/:slug/shares', ({ store, params, query }) => {
  const t = store.tenant(params.slug)
  if (!t) return notFound('tenant')
  const kind = query.get('target_kind')
  const active = query.get('active')
  const targetId = query.get('target_id')
  let items = [...t.shares].sort((a, b) => b.created_at.localeCompare(a.created_at))
  if (kind) items = items.filter((s) => s.target.kind === kind)
  if (targetId) items = items.filter((s) => s.target.id === targetId)
  if (active === 'true') items = items.filter((s) => s.active && !isExpired(s))
  if (active === 'false') items = items.filter((s) => !s.active || isExpired(s))
  return { json: paginate(items, parseListQuery(query)) }
})

route('GET', '/api/v1/t/:slug/shares/:id', ({ store, params }) => {
  const s = store.tenant(params.slug)?.shares.find((x) => x.id === params.id)
  return s ? { json: s } : notFound('share')
})

route('PATCH', '/api/v1/t/:slug/shares/:id', ({ store, params, body }) => {
  const t = store.tenant(params.slug)
  const s = t?.shares.find((x) => x.id === params.id)
  if (!t || !s) return notFound('share')
  const b = (body ?? {}) as { ttl?: string | null; scope?: Share['scope']; title?: string | null }
  if (b.ttl !== undefined) {
    if (b.ttl === null || b.ttl === '' || b.ttl === 'never') s.expires_at = null
    else {
      const ms = ttlToMs(b.ttl)
      if (!ms)
        return problem(400, 'validation_failed', 'bad ttl', {
          validation: {
            errors: [
              {
                path: 'ttl',
                code: 'PATTERN',
                severity: 'ERROR',
                message: 'Use a duration like 7d, 12h or 30m',
              },
            ],
          },
        })
      s.expires_at = iso(Date.now() + ms)
    }
  }
  if (b.scope) s.scope = b.scope
  if (b.title !== undefined) s.title = b.title?.trim() || undefined
  store.audit(params.slug, 'share.create', { kind: 'share', id: s.id, name: s.title })
  return { json: s }
})

route('DELETE', '/api/v1/t/:slug/shares/:id', ({ store, params }) => {
  const t = store.tenant(params.slug)
  const s = t?.shares.find((x) => x.id === params.id)
  if (!t || !s) return notFound('share')
  s.active = false
  s.revoked_at = iso()
  store.audit(params.slug, 'share.revoke', { kind: 'share', id: s.id, name: s.title })
  return noContent()
})

route('POST', '/api/v1/t/:slug/shares/:id:rebuild', ({ store, params }) => {
  const t = store.tenant(params.slug)
  const s = t?.shares.find((x) => x.id === params.id)
  if (!t || !s) return notFound('share')
  if (!s.active) return problem(409, 'share_revoked', 'a revoked share cannot be rebuilt')
  s.captured_at = iso()
  store.audit(params.slug, 'share.rebuild', { kind: 'share', id: s.id, name: s.title })
  return { json: s }
})

// ---------------------------------------------------------------------------------------------
// Public share snapshot
// ---------------------------------------------------------------------------------------------

function findShare(store: MockStore, token: string): { t: TenantData; share: Share } | undefined {
  for (const t of tenantsOf(store)) {
    const share = t.shares.find((s) => s.token === token)
    if (share) return { t, share }
  }
  return undefined
}

function shareGone(): ReturnType<typeof problem> {
  return problem(404, 'share_gone', 'this shared report was revoked or has expired')
}

// The publication of one run: what the package's report shows about it.
function sharedRun(t: TenantData, run: Schemas['Run']): SharedRun {
  const live = t.runLive[run.id]
  const test = run.pack ? testOf(run.pack.test) : undefined
  const base: SharedRun = {
    name: run.name,
    status: run.status,
    started_at: run.started_at ?? undefined,
    finished_at: run.finished_at ?? undefined,
    duration: run.duration ?? undefined,
    summary: run.summary ?? {},
    timeline: live?.events.length ? live.events : [],
  }
  if (!run.pack || !test) return base
  return {
    ...base,
    pack: {
      test: run.pack.test,
      closure_sha256: run.pack.closure_sha256,
      inputs: Object.fromEntries(
        Object.entries(run.pack_spec?.inputs ?? {}).map(([k, v]) => [k, String(v)])
      ),
      timeline: timelineOf(run, specOf(run)),
      measures: Object.fromEntries(
        test.test.measures.map((m) => [m.key, { unit: m.unit, better: m.better }])
      ),
      machines: (run.pack_spec?.topology?.roles ?? [])
        .filter((role) => role.created > 0)
        .flatMap((role) =>
          Array.from({ length: role.created }, (_, i) => ({
            name: `${role.key}-${i + 1}`,
            role: role.key,
            vcpu: role.vcpu,
            ram_gb: role.ram_gb,
          }))
        ),
      texts: PACKS.find((p) => p.name === packNameOf(run))?.texts,
    },
  }
}

function specOf(run: Schemas['Run']): Parameters<typeof timelineOf>[1] {
  return {
    id: run.id,
    name: run.name,
    test: run.pack?.test ?? '',
    packName: packNameOf(run),
    inputs: run.pack_spec?.inputs ?? {},
    status: run.status,
    phase: run.phase,
    startedMinAgo: 0,
    durationMin: 0,
    author: run.author,
    providerId: run.snapshot.provider_profile.id,
  }
}

function packNameOf(run: Schemas['Run']): string {
  return run.pack?.test.split('/')[1]?.split('@')[0] ?? ''
}

type SnapshotResult = { snap: ShareSnapshot } | { err: HandlerResult }

function snapshotOf(store: MockStore, t: TenantData, share: Share): SnapshotResult {
  const base = {
    kind: share.target.kind,
    scope: share.scope,
    title: share.title,
    captured_at: share.captured_at ?? share.created_at,
    tenant_name: t.tenant.public_name ?? t.tenant.name,
  }
  if (share.target.kind === 'run') {
    const run = t.runs.find((r) => r.id === share.target.id)
    if (!run) return { err: notFound('shared run') }
    return { snap: { ...base, run: sharedRun(t, run) } }
  }
  const cmp: Comparison | undefined = buildComparison(
    t,
    store,
    share.target.run_ids ?? [],
    share.target.run_ids?.[0]
  )
  if (!cmp) return { err: notFound('shared comparison') }
  return { snap: { ...base, comparison: cmp } }
}

function resolvePublic(store: MockStore, token: string) {
  const hit = findShare(store, token)
  if (!hit) return { gone: notFound('share') }
  if (!hit.share.active || isExpired(hit.share)) return { gone: shareGone() }
  return hit
}

route('GET', '/api/v1/public/share/:token', ({ store, params }) => {
  const hit = resolvePublic(store, params.token)
  if ('gone' in hit) return hit.gone
  hit.share.view_count = (hit.share.view_count ?? 0) + 1
  const res = snapshotOf(store, hit.t, hit.share)
  if ('err' in res) return res.err
  return { json: res.snap, headers: { 'x-robots-tag': 'noindex' } }
})

route('POST', '/api/v1/public/share/:token/grafana-session', ({ store, params }) => {
  const hit = resolvePublic(store, params.token)
  if ('gone' in hit) return hit.gone
  if (hit.share.scope === 'overview')
    return problem(403, 'scope_denied', 'this share does not include metrics')
  const run =
    hit.share.target.kind === 'run'
      ? hit.t.runs.find((r) => r.id === hit.share.target.id)
      : undefined
  const from = run?.started_at ? new Date(run.started_at).getTime() : Date.now() - 3_600_000
  const to = run?.finished_at ? new Date(run.finished_at).getTime() : Date.now()
  const qs = `?orgId=1&from=${from}&to=${to}&var-share=${hit.share.token}&kiosk`
  return {
    json: {
      expires_at: iso(Date.now() + 3_600_000),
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

// ---------------------------------------------------------------------------------------------
// Export
// ---------------------------------------------------------------------------------------------

function fmt(v: number | undefined, unit?: string): string {
  if (v === undefined) return '—'
  return unit ? `${Math.round(v * 100) / 100} ${unit}` : String(Math.round(v * 100) / 100)
}

function runMarkdown(r: SharedRun, title: string, captured: string, tenant?: string): string {
  const lines = [
    `# ${title}`,
    '',
    `_Shared report · captured ${captured}${tenant ? ` · ${tenant}` : ''}_`,
    '',
    '## Summary',
    '',
    '| | |',
    '|---|---|',
    `| Status | ${r.status} |`,
    `| Started | ${r.started_at ?? '—'} |`,
    `| Duration | ${r.duration ?? '—'} |`,
    ...(r.pack
      ? [
          `| Test | ${r.pack.test} |`,
          `| Inputs | ${Object.entries(r.pack.inputs)
            .map(([k, v]) => `${k}=${v}`)
            .join(', ')} |`,
        ]
      : []),
    '',
    '## Timeline',
    '',
    ...r.timeline.map((e) => `- ${e.at} — ${e.title}${e.subject ? ` (${e.subject})` : ''}`),
    '',
  ]
  return lines.join('\n')
}

function comparisonMarkdown(c: Comparison, title: string): string {
  const head = `| Metric | ${c.columns.map((col) => col.name ?? col.run_id).join(' | ')} |`
  const sep = `|---|${c.columns.map(() => '---').join('|')}|`
  const rows = c.metrics.map(
    (m) =>
      `| ${m.title ?? m.key} | ${m.cells
        .map((cell) =>
          cell.present
            ? `${fmt(cell.value, m.unit)}${cell.diff_pct !== undefined ? ` (${cell.diff_pct > 0 ? '+' : ''}${cell.diff_pct}%)` : ''}`
            : '—'
        )
        .join(' | ')} |`
  )
  return [`# ${title}`, '', head, sep, ...rows, ''].join('\n')
}

function comparisonCsv(c: Comparison): string {
  const rows = [
    ['metric', 'unit', ...c.columns.map((col) => col.name ?? col.run_id)],
    ...c.metrics.map((m) => [
      m.key,
      m.unit ?? '',
      ...m.cells.map((cell) => (cell.present ? String(cell.value ?? '') : '')),
    ]),
  ]
  return rows
    .map((row) => row.map((v) => `"${String(v).replace(/"/g, '""')}"`).join(','))
    .join('\n')
}

route('GET', '/api/v1/public/share/:token/export', ({ store, params, query }) => {
  const hit = resolvePublic(store, params.token)
  if ('gone' in hit) return hit.gone
  const res = snapshotOf(store, hit.t, hit.share)
  if ('err' in res) return res.err
  const snap = res.snap
  const format = query.get('format') ?? 'json'
  const title = snap.title ?? snap.run?.name ?? `Comparison ${hit.share.token}`
  if (format === 'json') return { json: snap }
  let md = ''
  let csv = ''
  if (snap.run) {
    md = runMarkdown(snap.run, title, snap.captured_at, snap.tenant_name)
    csv = ['metric,value', `"status","${snap.run.status}"`].join('\n')
  } else if (snap.comparison) {
    md = comparisonMarkdown(snap.comparison, title)
    csv = comparisonCsv(snap.comparison)
  }
  if (format === 'csv') return { text: csv, contentType: 'text/csv' }
  if (format === 'pdf')
    return {
      text: `> PDF rendering is not available in the mock API — this is the Markdown source of the report.\n\n${md}`,
      contentType: 'text/markdown',
    }
  return { text: md, contentType: 'text/markdown' }
})
