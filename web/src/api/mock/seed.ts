import type {
  CatalogProvider,
  Example,
  Me,
  ProviderProfile,
  QuotaReport,
  Run,
  RunOverview,
  RunPhase,
  RunSummary,
  Schedule,
  Schemas,
  Share,
  Tenant,
  TenantSettings,
  UserRef,
  Webhook,
  WebhookDelivery,
} from '@api/types'
import lakehouse from './stands/lakehouse.json'
import patroni from './stands/patroni.json'
import type { MockStore, RunLive, TenantData } from './store'
import { daysAgo, durationStr, hoursAgo, iso, minutesAgo, pick, rng } from './util'

// ---------- users ----------
const ADMIN_ID = 'u-admin'
export const users: { ref: UserRef; email: string; admin: boolean }[] = [
  {
    ref: { id: ADMIN_ID, display_name: 'Alex Morgan' },
    email: 'alex@stroppy.example',
    admin: true,
  },
  { ref: { id: 'u-olga', display_name: 'Olga Petrova' }, email: 'olga@example.com', admin: false },
  { ref: { id: 'u-max', display_name: 'Max Ivanov' }, email: 'max@example.com', admin: false },
  { ref: { id: 'u-lena', display_name: 'Lena Sidorova' }, email: 'lena@example.com', admin: false },
]
const [admin, olga, max, lena] = users.map((u) => u.ref)

// ---------- packages ----------
// The demo ships three system packages; every run pins one of their tests.
interface StepFixture {
  key: string
  phase: Run['phase']
  expectedMin?: number
}

interface MeasureFixture {
  key: string
  unit: string
  better: 'higher' | 'lower'
  base: number
}

interface RankFixture {
  key: string
  measure: string
  compareBy: string[]
}

interface TestFixture {
  key: string
  steps: StepFixture[]
  measures: MeasureFixture[]
  ranks: RankFixture[]
  inputs: Record<string, unknown>
}

interface PackFixture {
  owner: string
  name: string
  description: string
  version: string
  tests: TestFixture[]
  texts: Record<'en' | 'ru', Record<string, string>>
}

const tpccTexts = {
  en: {
    'tests.tpcc': 'TPC-C',
    'tests.tpcc-ha': 'TPC-C HA',
    'measures.tpmc': 'tpmC',
    'measures.p99': 'Latency p99',
    'inputs.version': 'PostgreSQL version',
    'inputs.replicas': 'Replicas',
    'inputs.warehouses': 'Warehouses',
    'ranks.tpmc': 'By throughput',
    'steps.load_data': 'Load data',
    'steps.run': 'Run',
    'steps.collect_verdict': 'Collect verdict',
    'columns.subject': 'Run',
    'columns.result': 'Result',
  },
  ru: {
    'tests.tpcc': 'TPC-C',
    'tests.tpcc-ha': 'TPC-C HA',
    'measures.tpmc': 'tpmC',
    'measures.p99': 'Задержка p99',
    'inputs.version': 'Версия PostgreSQL',
    'inputs.replicas': 'Реплики',
    'inputs.warehouses': 'Склады',
    'ranks.tpmc': 'По пропускной способности',
    'steps.load_data': 'Загрузка данных',
    'steps.run': 'Нагрузка',
    'steps.collect_verdict': 'Сбор вердикта',
    'columns.subject': 'Прогон',
    'columns.result': 'Результат',
  },
} as const satisfies PackFixture['texts']

const tpcbTexts = {
  en: {
    'tests.tpcb_mysql': 'TPC-B on MySQL',
    'tests.tpcb_cockroach': 'TPC-B on CockroachDB',
    'measures.tps': 'Transactions per second',
    'measures.p99': 'Latency p99',
    'inputs.version': 'Database version',
    'inputs.scale': 'Scale factor',
    'ranks.tps': 'By throughput',
    'steps.load_data': 'Load data',
    'steps.run': 'Run',
    'columns.subject': 'Run',
    'columns.result': 'Result',
  },
  ru: {
    'tests.tpcb_mysql': 'TPC-B на MySQL',
    'tests.tpcb_cockroach': 'TPC-B на CockroachDB',
    'measures.tps': 'Транзакций в секунду',
    'measures.p99': 'Задержка p99',
    'inputs.version': 'Версия СУБД',
    'inputs.scale': 'Масштаб',
    'ranks.tps': 'По пропускной способности',
    'steps.load_data': 'Загрузка данных',
    'steps.run': 'Нагрузка',
    'columns.subject': 'Прогон',
    'columns.result': 'Результат',
  },
} as const satisfies PackFixture['texts']

const postgresTexts = {
  en: {
    'tests.tpch': 'TPC-H',
    'tests.banking_postgres': 'Banking',
    'measures.geomean': 'Query time, geometric mean',
    'measures.tps': 'Transactions per second',
    'measures.p99': 'Latency p99',
    'inputs.version': 'PostgreSQL version',
    'inputs.scale_factor': 'Scale factor',
    'inputs.branches': 'Branches',
    'ranks.geomean': 'By query time',
    'ranks.tps': 'By throughput',
    'steps.load_data': 'Load data',
    'steps.queries': 'Queries',
    'steps.run': 'Run',
    'columns.subject': 'Run',
    'columns.result': 'Result',
  },
  ru: {
    'tests.tpch': 'TPC-H',
    'tests.banking_postgres': 'Банковский тест',
    'measures.geomean': 'Время запроса, среднее геометрическое',
    'measures.tps': 'Транзакций в секунду',
    'measures.p99': 'Задержка p99',
    'inputs.version': 'Версия PostgreSQL',
    'inputs.scale_factor': 'Масштаб',
    'inputs.branches': 'Отделения',
    'ranks.geomean': 'По времени запроса',
    'ranks.tps': 'По пропускной способности',
    'steps.load_data': 'Загрузка данных',
    'steps.queries': 'Запросы',
    'steps.run': 'Нагрузка',
    'columns.subject': 'Прогон',
    'columns.result': 'Результат',
  },
} as const satisfies PackFixture['texts']

const TPCC: TestFixture = {
  key: 'tpcc',
  steps: [
    { key: 'load_data', phase: 'deploying', expectedMin: 4 },
    { key: 'run', phase: 'workload', expectedMin: 30 },
  ],
  measures: [
    { key: 'tpmc', unit: 'tpmC', better: 'higher', base: 42_000 },
    { key: 'p99', unit: 'ms', better: 'lower', base: 18 },
  ],
  ranks: [{ key: 'tpmc', measure: 'tpmc', compareBy: ['version', 'replicas'] }],
  inputs: { version: 17, replicas: 0, warehouses: 100 },
}

const TPCC_HA: TestFixture = {
  ...TPCC,
  key: 'tpcc-ha',
  steps: [
    { key: 'load_data', phase: 'deploying', expectedMin: 6 },
    { key: 'run', phase: 'workload', expectedMin: 30 },
    { key: 'collect_verdict', phase: 'collecting', expectedMin: 1 },
  ],
  measures: [
    { key: 'tpmc', unit: 'tpmC', better: 'higher', base: 33_000 },
    { key: 'p99', unit: 'ms', better: 'lower', base: 24 },
  ],
  ranks: [{ key: 'tpmc', measure: 'tpmc', compareBy: ['version'] }],
  inputs: { version: 17, replicas: 2, warehouses: 100 },
}

const TPCB_MYSQL: TestFixture = {
  key: 'tpcb_mysql',
  steps: [
    { key: 'load_data', phase: 'deploying', expectedMin: 3 },
    { key: 'run', phase: 'workload', expectedMin: 20 },
  ],
  measures: [
    { key: 'tps', unit: 'tps', better: 'higher', base: 9_400 },
    { key: 'p99', unit: 'ms', better: 'lower', base: 12 },
  ],
  ranks: [{ key: 'tps', measure: 'tps', compareBy: ['version', 'scale'] }],
  inputs: { version: 17, scale: 50 },
}

const TPCB_COCKROACH: TestFixture = {
  ...TPCB_MYSQL,
  key: 'tpcb_cockroach',
  measures: [
    { key: 'tps', unit: 'tps', better: 'higher', base: 6_100 },
    { key: 'p99', unit: 'ms', better: 'lower', base: 21 },
  ],
}

const TPCH: TestFixture = {
  key: 'tpch',
  steps: [
    { key: 'load_data', phase: 'deploying', expectedMin: 5 },
    { key: 'queries', phase: 'workload', expectedMin: 12 },
  ],
  measures: [{ key: 'geomean', unit: 'ms', better: 'lower', base: 840 }],
  ranks: [{ key: 'geomean', measure: 'geomean', compareBy: ['scale_factor'] }],
  inputs: { version: 17, scale_factor: 1 },
}

const BANKING: TestFixture = {
  key: 'banking_postgres',
  steps: [
    { key: 'load_data', phase: 'deploying', expectedMin: 2 },
    { key: 'run', phase: 'workload', expectedMin: 15 },
  ],
  measures: [
    { key: 'tps', unit: 'tps', better: 'higher', base: 3_200 },
    { key: 'p99', unit: 'ms', better: 'lower', base: 26 },
  ],
  ranks: [{ key: 'tps', measure: 'tps', compareBy: ['branches'] }],
  inputs: { version: 17, branches: 8 },
}

export const PACKS: PackFixture[] = [
  {
    owner: 'stroppy',
    name: 'postgres-tpcc',
    description: 'TPC-C on PostgreSQL',
    version: '0.1.0',
    tests: [TPCC, TPCC_HA],
    texts: tpccTexts,
  },
  {
    owner: 'stroppy',
    name: 'postgres-tpcb',
    description: 'TPC-B on engines with a MySQL or CockroachDB dialect',
    version: '0.1.0',
    tests: [TPCB_MYSQL, TPCB_COCKROACH],
    texts: tpcbTexts,
  },
  {
    owner: 'stroppy',
    name: 'postgres',
    description: 'Analytics and banking workloads on PostgreSQL',
    version: '0.1.0',
    tests: [TPCH, BANKING],
    texts: postgresTexts,
  },
]

export function packOf(name: string): PackFixture {
  const p = PACKS.find((pack) => pack.name === name)
  if (!p) throw new Error(`mock: unknown pack ${name}`)
  return p
}

export function testOf(testAddress: string): { pack: PackFixture; test: TestFixture } {
  // Both `owner/name@version/key` (a pinned release) and
  // `owner/name@vN/version/key` (a line) name the package before its `@`.
  const parts = testAddress.split('/')
  const key = parts.at(-1) ?? ''
  const line = (parts.find((part) => part.includes('@')) ?? parts.at(-2) ?? '').split('@')[0]
  const pack = PACKS.find((p) => p.name === line)
  const test = pack?.tests.find((t) => t.key === key)
  if (!pack || !test) throw new Error(`mock: unknown test ${testAddress}`)
  return { pack, test }
}

// Deterministic measures of a completed run: the test's measures around
// their base, moved by the run's inputs and a stable seed.
export function measuresOf(run: Run): Record<string, number> {
  const address = run.pack?.test ?? ''
  const { test } = testOf(address)
  const r = rng(Number.parseInt(run.id.slice(0, 8), 16) || 1)
  const inputs = run.pack_spec?.inputs ?? {}
  const out: Record<string, number> = {}
  for (const m of test.measures) {
    const scale =
      (typeof inputs.warehouses === 'number' ? inputs.warehouses / 100 : 1) *
      (typeof inputs.scale === 'number' ? inputs.scale / 50 : 1) *
      (typeof inputs.nodes === 'number' ? inputs.nodes / 3 : 1)
    const noise = 0.85 + r() * 0.3
    const v = m.base * scale * noise
    out[m.key] = m.better === 'higher' ? Math.round(v) : Math.round(v * 10) / 10
  }
  return out
}

// ---------- examples ----------
export function examples(): Example[] {
  return [
    {
      id: 'tpcc-postgres-smoke',
      use: 'smoke',
      pack: 'stroppy/postgres-tpcc',
      test: 'stroppy/postgres-tpcc@v0/tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 10 },
    },
    {
      id: 'tpcc-postgres-standard',
      use: 'benchmark',
      pack: 'stroppy/postgres-tpcc',
      test: 'stroppy/postgres-tpcc@v0/tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 50 },
    },
    {
      id: 'tpcc-postgres-ha',
      use: 'benchmark',
      pack: 'stroppy/postgres-tpcc',
      test: 'stroppy/postgres-tpcc@v0/tpcc-ha',
      inputs: { version: 17, replicas: 2, warehouses: 100 },
    },
    {
      id: 'tpcb-mysql',
      use: 'benchmark',
      pack: 'stroppy/postgres-tpcb',
      test: 'stroppy/postgres-tpcb@v0/tpcb_mysql',
      inputs: { version: 17, scale: 50 },
    },
    {
      id: 'tpcb-cockroach',
      use: 'benchmark',
      pack: 'stroppy/postgres-tpcb',
      test: 'stroppy/postgres-tpcb@v0/tpcb_cockroach',
      inputs: { version: 17, scale: 50 },
    },
    {
      id: 'tpch-postgres',
      use: 'analytics',
      pack: 'stroppy/postgres',
      test: 'stroppy/postgres@v0/tpch',
      inputs: { version: 17, scale_factor: 1 },
    },
    {
      id: 'banking-postgres',
      use: 'benchmark',
      pack: 'stroppy/postgres',
      test: 'stroppy/postgres@v0/banking_postgres',
      inputs: { version: 17, branches: 8 },
    },
  ]
}

// ---------- provider profiles ----------
export const providersFixture: ProviderProfile[] = [
  {
    id: 'prov-yc-main',
    name: 'yc-benchmarks',
    kind: 'yandex',
    status: 'ready',
    verified_at: daysAgo(30),
    settings: {
      cloud_id: 'b1gxxxxxxxxxxxxxxxxx',
      folder_id: 'b1gyyyyyyyyyyyyyyyyy',
      zone: 'ru-central1-a',
    },
    quotas_observed_at: minutesAgo(4),
    created_at: daysAgo(45),
    created_by: max,
  },
  {
    id: 'prov-aws-eu',
    name: 'aws-eu-central',
    kind: 'aws',
    status: 'ready',
    verified_at: daysAgo(10),
    settings: { region: 'eu-central-1', vpc: 'vpc-0a1b2c3d' },
    quotas_observed_at: hoursAgo(1),
    created_at: daysAgo(12),
    created_by: olga,
  },
  {
    id: 'prov-yc-broken',
    name: 'yc-old-key',
    kind: 'yandex',
    status: 'failed',
    status_reason: 'engine_baseline',
    verified_at: null,
    settings: {
      cloud_id: 'b1gzzzzzzzzzzzzzzzzz',
      folder_id: 'b1gwwwwwwwwwwwwwwwww',
      zone: 'ru-central1-b',
    },
    created_at: daysAgo(60),
    created_by: lena,
  },
]

export function catalogProviders(): CatalogProvider[] {
  return [
    {
      kind: 'yandex',
      title: 'Yandex Cloud',
      settings_schema: 'provider.yandex.settings',
      credentials_schema: 'provider.yandex.credentials',
      locations: [
        { id: 'ru-central1-a', title: 'ru-central1-a' },
        { id: 'ru-central1-b', title: 'ru-central1-b' },
        { id: 'ru-central1-d', title: 'ru-central1-d' },
      ],
    },
    {
      kind: 'aws',
      title: 'AWS',
      settings_schema: 'provider.aws.settings',
      credentials_schema: 'provider.aws.credentials',
      locations: [
        { id: 'eu-central-1', title: 'Frankfurt' },
        { id: 'eu-north-1', title: 'Stockholm' },
        { id: 'us-east-1', title: 'N. Virginia' },
      ],
    },
  ]
}

export function quotasFor(): Record<string, QuotaReport> {
  return {
    'prov-yc-main': {
      observed_at: minutesAgo(4),
      stale: false,
      scope: 'folder b1gy…',
      quotas: [
        {
          name: 'compute.instances.count',
          title: 'Instances',
          unit: 'instances',
          limit: 100,
          used: 23,
        },
        {
          name: 'compute.instanceCores.count',
          title: 'vCPU',
          unit: 'cores',
          limit: 512,
          used: 196,
        },
        {
          name: 'vpc.externalStaticAddresses.count',
          title: 'Public IPs',
          unit: 'addresses',
          limit: 32,
          used: 11,
        },
      ],
    },
    'prov-aws-eu': {
      observed_at: hoursAgo(1),
      stale: true,
      scope: 'eu-central-1',
      quotas: [
        {
          name: 'ec2.standard.vcpus',
          title: 'On-demand vCPU (standard)',
          unit: 'vcpus',
          limit: 256,
          used: 64,
        },
        { name: 'ebs.gp3.storage', title: 'gp3 storage', unit: 'tib', limit: 50, used: 3.2 },
      ],
    },
    'prov-yc-broken': {
      observed_at: null,
      stale: true,
      unavailable_reason: 'engine_baseline',
      quotas: [],
    },
  }
}

// ---------- webhooks ----------
function webhooksFor(): { webhooks: Webhook[]; deliveries: Record<string, WebhookDelivery[]> } {
  const webhooks: Webhook[] = [
    {
      id: 'wh-ci',
      url: 'https://ci.example.com/hooks/stroppy',
      events: ['run.finished', 'run.failed'],
      enabled: true,
      description: 'GitLab CI status relay',
      last_delivery: { at: minutesAgo(35), status: 'success' },
      created_at: daysAgo(20),
    },
    {
      id: 'wh-slack',
      url: 'https://hooks.slack.com/services/T000/B000/XXXX',
      events: ['run.started', 'run.finished', 'run.failed', 'run.cancelled'],
      enabled: false,
      description: 'Slack #benchmarks',
      last_delivery: { at: daysAgo(2), status: 'failed' },
      created_at: daysAgo(15),
    },
  ]
  const deliveries: Record<string, WebhookDelivery[]> = {
    'wh-ci': Array.from({ length: 12 }, (_, i) => ({
      id: `d-ci-${i}`,
      event: pick(['run.finished', 'run.failed'] as const, i),
      status: i === 3 ? 'failed' : 'success',
      attempts: i === 3 ? 5 : 1,
      last_attempt_at: hoursAgo(i * 3),
      response_status: i === 3 ? 502 : 200,
      error: i === 3 ? 'upstream returned 502 Bad Gateway' : undefined,
      payload: { run_id: `run-${i}`, status: 'completed' },
      created_at: hoursAgo(i * 3 + 0.1),
    })),
    'wh-slack': Array.from({ length: 4 }, (_, i) => ({
      id: `d-sl-${i}`,
      event: 'run.finished' as const,
      status: 'failed',
      attempts: 5,
      last_attempt_at: daysAgo(2 + i),
      response_status: 404,
      error: 'channel_not_found',
      created_at: daysAgo(2 + i),
    })),
  }
  return { webhooks, deliveries }
}

// ---------- schedules ----------
function schedulesFor(): Schedule[] {
  return [
    {
      id: 'sched-tpcc-nightly',
      name: 'tpcc-nightly',
      target: { kind: 'preset', id: 'preset-tpcc-standard', name: 'tpcc-standard' },
      cron: '0 2 * * *',
      timezone: 'Europe/Moscow',
      enabled: true,
      next_run_at: minutesAgo(-60 * 10),
      overrides: { provider_profile_id: 'prov-yc-main', keep: '24h' },
      last_run: {
        kind: 'run',
        id: 'run-tpcc-1',
        name: 'TPC-C 100wh #31',
        status: 'completed',
        at: daysAgo(1),
      },
      author: admin,
      created_at: daysAgo(40),
      updated_at: daysAgo(2),
    },
    {
      id: 'sched-tpch-weekly',
      name: 'tpch-weekly',
      target: { kind: 'matrix', id: 'matrix-tpch-scale', name: 'tpch-scale' },
      cron: '0 4 * * 1',
      timezone: 'Europe/Moscow',
      enabled: false,
      next_run_at: null,
      author: olga,
      created_at: daysAgo(25),
      updated_at: daysAgo(6),
    },
  ]
}

// ---------- shares ----------
function sharesFor(tenant: 'main' | 'acme'): Share[] {
  const run = (id: string, name: string, scope: Share['scope'], days: number): Share => ({
    id: `share-${id}`,
    token: `shr_${id}`,
    url: `/s/shr_${id}`,
    target: { kind: 'run', id, name },
    scope,
    title: name,
    active: true,
    expires_at: null,
    captured_at: daysAgo(days),
    view_count: days * 7,
    created_at: daysAgo(days),
  })
  const base = [
    run('run-tpcc-1', 'TPC-C 100wh #31', 'metrics', 3),
    run('run-tpch-1', 'TPC-H sf1 #12', 'metrics', 6),
  ]
  if (tenant === 'acme')
    base.push({
      id: 'share-mr-1',
      token: 'shr_mr_1',
      url: '/s/shr_mr_1',
      target: { kind: 'matrix_run', id: 'mr-1', name: 'tpch-scale' },
      scope: 'metrics',
      title: 'TPC-H scale matrix',
      active: true,
      expires_at: null,
      captured_at: daysAgo(2),
      created_at: daysAgo(2),
    })
  return base
}

// ---------- run fixtures ----------
const PHASES: RunPhase[] = ['provisioning', 'deploying', 'workload', 'collecting', 'teardown']

export interface RunSpec {
  id: string
  name: string
  test: string // stroppy/<pack>@<version>/<key>
  packName: string
  inputs: Record<string, unknown>
  status: Run['status']
  phase: Run['phase']
  startedMinAgo: number
  durationMin: number
  author: UserRef
  providerId: string
  trigger?: Run['trigger']
  labels?: Record<string, string>
  notes?: string
  keep?: string
  rating?: { tenant?: boolean; global?: boolean }
  standOp?: { stand: string; kind: 'enroll' | 'deploy'; machines?: string[] }
  /** The plan of a published test, as the server computed it. */
  stand?: Schemas['PackRunTopology']
}

// Machines of a test: the roles its stand takes, from its inputs.
function rolesFor(spec: RunSpec): { role: string; count: number; size: string }[] {
  if (spec.stand) return spec.stand.roles.map((r) => ({ role: r.key, count: r.count, size: 'm' }))
  const replicas = spec.inputs.replicas === 2 ? 3 : 1
  if (spec.packName === 'postgres' && spec.test.endsWith('tpch'))
    return [
      { role: 'db', count: 1, size: 'l' },
      { role: 'runner', count: 1, size: 'l' },
    ]
  return [
    { role: 'db', count: replicas, size: 'm' },
    { role: 'runner', count: 1, size: 'm' },
  ]
}

// The plan a run was given, as the contract's PackRunSpec names it.
function packSpecOf(spec: RunSpec): Schemas['PackRunSpec'] {
  const roles = rolesFor(spec)
  return {
    inputs: Object.fromEntries(Object.entries(spec.inputs).map(([k, v]) => [k, String(v)])),
    topology: spec.stand ?? {
      roles: roles.map((r) => ({
        key: r.role,
        size: r.size,
        count: r.count,
        created: spec.status === 'pending' ? 0 : r.count,
      })),
      components: [],
      resources: [],
      links: [],
    },
  }
}

const SUMMARY_PROV = (providerId: string): Schemas['Ref'] => ({ id: providerId, name: providerId })

// The run record.
export function buildRun(spec: RunSpec): Run {
  const created = minutesAgo(spec.startedMinAgo + spec.durationMin + 5)
  const started = spec.startedMinAgo > 0 ? minutesAgo(spec.startedMinAgo) : null
  const finished =
    spec.status === 'completed' || spec.status === 'failed' || spec.status === 'cancelled'
      ? minutesAgo(Math.max(0, spec.startedMinAgo - spec.durationMin))
      : null
  const { test } = testOf(spec.test)
  const done = spec.status === 'completed'
  const current =
    spec.status === 'running' ? test.steps.findIndex((s) => s.phase === spec.phase) : -1
  const step = current >= 0 ? test.steps[current] : undefined
  const provider = providersFixture.find((p) => p.id === spec.providerId)
  const summary: RunSummary = {
    provider_kind: provider?.kind,
    provider_profile: SUMMARY_PROV(spec.providerId),
    progress_pct: done ? 100 : spec.status === 'running' ? 30 : 0,
    phase_progress_pct: done ? 100 : spec.status === 'running' ? 45 : 0,
    ...(step && spec.status === 'running'
      ? { pack_step: { key: step.key, started_at: minutesAgo(2), ratio: 0.45 } }
      : {}),
  }
  return {
    id: spec.id,
    name: spec.name,
    status: spec.status,
    phase: spec.phase,
    status_reason: spec.status === 'failed' ? 'load_data refused the inputs' : undefined,
    stand_kept: spec.keep !== undefined,
    keep_until: spec.keep !== undefined ? minutesAgo(-24 * 60) : null,
    trigger: spec.trigger ?? 'manual',
    snapshot: {
      provider_profile: { id: spec.providerId, name: provider?.name },
      keep: spec.keep,
    },
    pack: { test: spec.test, closure_sha256: `sha256:${spec.id.slice(0, 12)}` },
    pack_spec: packSpecOf(spec),
    stand_op: spec.standOp
      ? { stand: spec.standOp.stand, kind: spec.standOp.kind, machines: spec.standOp.machines }
      : undefined,
    rating: { tenant: spec.rating?.tenant ?? true, global: spec.rating?.global ?? false },
    notes: spec.notes,
    labels: spec.labels,
    author: spec.author,
    created_at: created,
    started_at: started,
    finished_at: finished,
    duration: started
      ? durationStr(
          ((finished ? Date.parse(finished) : Date.now()) - Date.parse(started)) as number
        )
      : undefined,
    summary,
  }
}

// The live record: machines, components, phases with steps, first events,
// empty logs and metrics (the simulation fills them in).
export function buildLive(run: Run, spec: RunSpec, seedNum: number): RunLive {
  const { test } = testOf(spec.test)
  const roles = rolesFor(spec)
  const r = rng(seedNum)
  const startedMs = run.started_at ? Date.parse(run.started_at) : Date.now()
  const machines: RunOverview['machines'] = roles.flatMap((role) =>
    Array.from({ length: role.count }, (_, i) => ({
      name: spec.stand ? `${role.role}-${i + 1}` : `${spec.id}-${role.role}-${i + 1}`,
      role: role.role,
      status: run.status === 'pending' ? ('pending' as const) : ('ready' as const),
      presence: run.status === 'pending' ? ('offline' as const) : ('online' as const),
      agent_id: `agent-${role.role}-${i + 1}`,
      address: `10.130.0.${10 + Math.floor(r() * 200)}`,
      public_ip: undefined,
      size: role.size.toUpperCase(),
      provider_resource_id: `fhm${Math.floor(r() * 1_000_000)}`,
      last_heartbeat_at: iso(startedMs - Math.floor(r() * 60_000)),
    }))
  )
  const components: RunOverview['components'] = machines.flatMap((m): RunOverview['components'] =>
    spec.stand
      ? spec.stand.components
          .filter((c) => c.machines.includes(m.name) && !c.within)
          .map((c) => ({
            id: `${run.id}-${m.name}-${c.key}`,
            role: m.role,
            engine: c.key,
            image: c.image,
            machine: m.name,
            status: 'ready' as const,
            endpoints: [],
          }))
      : m.role === 'runner'
        ? [
            {
              id: `${m.name}-stroppy`,
              role: 'runner',
              engine: 'stroppy',
              image: 'ghcr.io/stroppy-io/stroppy:6.5',
              machine: m.name,
              status: 'ready' as const,
              endpoints: [],
            },
          ]
        : [
            {
              id: `${m.name}-postgres`,
              role: 'db',
              engine: 'postgres',
              image: `postgres:${spec.inputs.version ?? 17}`,
              machine: m.name,
              status: 'ready' as const,
              endpoints: [{ name: 'pg', address: m.address, port: 5432 }],
            },
          ]
  )
  const stepsFor = (phase: Run['phase']): RunOverview['phases'][number]['steps'] =>
    test.steps
      .filter((s) => s.phase === phase)
      .map((s, i) => ({
        id: `${phase}:${s.key}`,
        title: s.key,
        status:
          run.status === 'completed'
            ? 'completed'
            : run.status === 'failed' && s.key === 'load_data'
              ? 'failed'
              : 'pending',
        role: i === 0 ? 'runner' : undefined,
        machine: i === 0 ? machines[machines.length - 1]?.name : undefined,
        started_at: run.status === 'completed' ? iso(startedMs + i * 60_000) : null,
        finished_at: run.status === 'completed' ? iso(startedMs + (i + 1) * 60_000) : null,
      }))
  const phases: RunOverview['phases'] = PHASES.map((id) => {
    const idx = PHASES.indexOf(id)
    const phaseStatus =
      run.status === 'completed'
        ? 'completed'
        : run.status === 'pending'
          ? 'pending'
          : PHASES.indexOf(run.phase) === idx
            ? 'running'
            : idx < PHASES.indexOf(run.phase)
              ? 'completed'
              : 'pending'
    return {
      id,
      title: id,
      status: phaseStatus,
      started_at: phaseStatus === 'pending' ? null : iso(startedMs + idx * 60_000),
      finished_at: phaseStatus === 'completed' ? iso(startedMs + (idx + 1) * 60_000) : null,
      steps: stepsFor(id),
    }
  })
  return {
    overview: {
      run_id: run.id,
      status: run.status,
      phase: run.phase,
      progress_pct: run.summary?.progress_pct,
      source: 'live',
      observed_at: iso(),
      phases,
      components,
      machines,
      connectivity: {
        checked_at: iso(),
        total: 2,
        failed: 0,
        critical: 0,
        pairs: [],
        snapshots: [],
      },
    },
    events: [],
    logs: [],
    metrics: {},
    phaseIndex: 0,
    phaseStartedAt: run.started_at ? Date.parse(run.started_at) : Date.now(),
    stepIndex: 0,
    seq: 0,
  }
}

// First log lines and metric names for a live run.
function seedLive(run: Run, live: RunLive, seedNum: number): void {
  const r = rng(seedNum + 7)
  live.logs = Array.from({ length: 24 }, (_, i) => ({
    seq: i + 1,
    time: iso(Date.parse(run.started_at ?? iso()) + i * 45_000),
    level: i === 9 ? 'warn' : 'info',
    message: pick(
      [
        'agent: heartbeat ok',
        'agent: telemetry buffer flushed',
        'stroppy: step running',
        'agent: metrics batch published',
        'stroppy: workload workers healthy',
      ],
      i
    ),
    role: i % 3 === 0 ? 'runner' : 'db',
    machine: i % 3 === 0 ? undefined : `${run.id}-db-1`,
    container: i % 3 === 0 ? 'stroppy' : 'postgres',
    stream: 'stdout',
    phase: 'workload',
  }))
  for (const m of live.overview.machines) {
    live.metrics[`node_cpu_usage{machine="${m.name}"}`] = []
  }
  void r
}

// The package timeline the run page draws (GET /runs/{id}/timeline).
export function timelineOf(run: Run, spec: RunSpec): Schemas['PackRunTimeline'] {
  const { test } = testOf(spec.test)
  const startedMs = run.started_at ? Date.parse(run.started_at) : Date.now()
  const terminal = ['completed', 'failed', 'cancelled'].includes(run.status)
  let cursor = startedMs
  const steps = test.steps.map((s) => {
    const started = iso(cursor)
    const finished = terminal ? iso(cursor + (s.expectedMin ?? 5) * 60_000) : undefined
    cursor += (s.expectedMin ?? 5) * 60_000
    return {
      key: s.key,
      started_at: started,
      finished_at: finished,
      expected_ms: (s.expectedMin ?? 5) * 60_000,
    }
  })
  const phases = PHASES.map((id) => ({
    id,
    status:
      run.status === 'completed'
        ? ('completed' as const)
        : run.status === 'pending'
          ? ('pending' as const)
          : PHASES.indexOf(run.phase) === PHASES.indexOf(id)
            ? ('running' as const)
            : PHASES.indexOf(id) < PHASES.indexOf(run.phase)
              ? ('completed' as const)
              : ('pending' as const),
    started_at: undefined,
    finished_at: undefined,
    activities: [],
  }))
  return {
    steps,
    phases,
    alerts: [],
    failure:
      run.status === 'failed'
        ? { type: 'test', key: 'load_failed', step: 'load_data', params: { rows: '1000' } }
        : undefined,
  }
}

// ---------- tenants ----------
const PROV = {
  yc: 'prov-yc-main',
  aws: 'prov-aws-eu',
}

function membersFor(owner: UserRef, others: UserRef[]): TenantData['members'] {
  return [
    { user: { ...owner, email: 'alex@stroppy.example' }, role: 'owner', joined_at: daysAgo(90) },
    { user: { ...others[0], email: 'olga@example.com' }, role: 'admin', joined_at: daysAgo(80) },
    { user: { ...others[1], email: 'max@example.com' }, role: 'member', joined_at: daysAgo(70) },
    { user: { ...others[2], email: 'lena@example.com' }, role: 'viewer', joined_at: daysAgo(60) },
  ]
}

const DEFAULT_SETTINGS: TenantSettings = {
  run_retention_days: 30,
  default_rating: { tenant: true, global: false },
  default_keep: '0s',
}

const PROV_ID = 'prov-yc-main'

function tenantMain(): TenantData {
  const tenant: Tenant = {
    id: 'ten-main',
    slug: 'main',
    name: 'Stroppy Labs',
    description: 'Core team database benchmarks',
    status: 'active',
    owner: admin,
    public_name: 'stroppy-core',
    member_count: 4,
    created_at: daysAgo(90),
  }
  const specs: RunSpec[] = [
    {
      id: 'run-live-1',
      stand: patroni,
      name: 'TPC-C 100wh #42',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 100 },
      status: 'running',
      phase: 'workload',
      startedMinAgo: 9,
      durationMin: 18,
      author: max,
      providerId: PROV_ID,
      labels: { branch: 'main', ci: 'nightly' },
      rating: { tenant: true, global: false },
    },
    {
      id: 'run-live-2',
      name: 'TPC-B MySQL #7',
      test: 'stroppy/postgres-tpcb@0.1.0/tpcb_mysql',
      packName: 'postgres-tpcb',
      inputs: { version: 17, scale: 50 },
      status: 'running',
      phase: 'provisioning',
      startedMinAgo: 1,
      durationMin: 12,
      author: lena,
      providerId: PROV_ID,
    },
    {
      id: 'run-live-3',
      name: 'TPC-H sf1 #3',
      test: 'stroppy/postgres@0.1.0/tpch',
      packName: 'postgres',
      inputs: { version: 17, scale_factor: 1 },
      status: 'running',
      phase: 'deploying',
      startedMinAgo: 4,
      durationMin: 25,
      author: max,
      providerId: PROV.aws,
    },
    {
      id: 'run-op-1',
      name: 'Enroll bench-pg-1',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 10 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 240,
      durationMin: 6,
      author: olga,
      providerId: PROV_ID,
      standOp: { stand: 'bench-pg-1', kind: 'enroll', machines: ['bench-node-1'] },
    },
    {
      id: 'run-tpcc-1',
      name: 'TPC-C 100wh #31',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 100 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 30,
      durationMin: 35,
      author: max,
      providerId: PROV_ID,
      keep: '24h',
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-tpcc-2',
      name: 'TPC-C 50wh #30',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 50 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 26,
      durationMin: 22,
      author: olga,
      providerId: PROV_ID,
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-tpcc-3',
      stand: lakehouse,
      name: 'TPC-C HA #12',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc-ha',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 2, warehouses: 100 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 50,
      durationMin: 38,
      author: max,
      providerId: PROV_ID,
      rating: { tenant: true, global: false },
    },
    {
      id: 'run-tpcb-1',
      name: 'TPC-B MySQL #6',
      test: 'stroppy/postgres-tpcb@0.1.0/tpcb_mysql',
      packName: 'postgres-tpcb',
      inputs: { version: 17, scale: 50 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 20,
      durationMin: 24,
      author: lena,
      providerId: PROV_ID,
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-tpcb-2',
      name: 'TPC-B Cockroach #2',
      test: 'stroppy/postgres-tpcb@0.1.0/tpcb_cockroach',
      packName: 'postgres-tpcb',
      inputs: { version: 17, scale: 50 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 18,
      durationMin: 26,
      author: max,
      providerId: PROV.aws,
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-tpch-1',
      name: 'TPC-H sf1 #12',
      test: 'stroppy/postgres@0.1.0/tpch',
      packName: 'postgres',
      inputs: { version: 17, scale_factor: 1 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 40,
      durationMin: 18,
      author: olga,
      providerId: PROV.aws,
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-bank-1',
      name: 'Banking #9',
      test: 'stroppy/postgres@0.1.0/banking_postgres',
      packName: 'postgres',
      inputs: { version: 17, branches: 8 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 10,
      durationMin: 16,
      author: max,
      providerId: PROV_ID,
      rating: { tenant: true, global: false },
    },
    {
      id: 'run-fail-1',
      name: 'TPC-C 100wh #32',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 17, replicas: 0, warehouses: 100 },
      status: 'failed',
      phase: 'deploying',
      startedMinAgo: 60 * 4,
      durationMin: 4,
      author: lena,
      providerId: PROV_ID,
    },
    {
      id: 'run-cancel-1',
      name: 'TPC-H sf1 #13',
      test: 'stroppy/postgres@0.1.0/tpch',
      packName: 'postgres',
      inputs: { version: 17, scale_factor: 1 },
      status: 'cancelled',
      phase: 'workload',
      startedMinAgo: 60 * 8,
      durationMin: 9,
      author: max,
      providerId: PROV.aws,
    },
  ]
  const seeded = specs.map((spec, i) => {
    const run = buildRun(spec)
    const live = buildLive(run, spec, 100 + i)
    seedLive(run, live, 100 + i)
    return { run, live }
  })
  const { webhooks, deliveries } = webhooksFor()
  return {
    tenant,
    members: membersFor(admin, [olga, max, lena]),
    invites: [],
    tokens: [],
    settings: DEFAULT_SETTINGS,
    providers: providersFixture,
    quotas: quotasFor(),
    webhooks,
    deliveries,
    runs: seeded.map((s) => s.run),
    runLive: Object.fromEntries(seeded.map((s) => [s.run.id, s.live])),
    schedules: schedulesFor(),
    shares: sharesFor('main'),
    audit: [],
    favorites: new Set(['run:run-tpcc-1']),
  }
}

function tenantAcme(): TenantData {
  const tenant: Tenant = {
    id: 'ten-acme',
    slug: 'acme',
    name: 'Acme Corp',
    description: 'Foreign benchmarks, published to the global rating',
    status: 'active',
    owner: olga,
    public_name: 'acme-labs',
    member_count: 2,
    created_at: daysAgo(70),
  }
  const specs: RunSpec[] = [
    {
      id: 'run-acme-1',
      name: 'TPC-C 100wh #5',
      test: 'stroppy/postgres-tpcc@0.1.0/tpcc',
      packName: 'postgres-tpcc',
      inputs: { version: 16, replicas: 0, warehouses: 100 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 34,
      durationMin: 33,
      author: olga,
      providerId: PROV.aws,
      rating: { tenant: true, global: true },
    },
    {
      id: 'run-acme-2',
      name: 'TPC-B Cockroach #1',
      test: 'stroppy/postgres-tpcb@0.1.0/tpcb_cockroach',
      packName: 'postgres-tpcb',
      inputs: { version: 17, scale: 50 },
      status: 'completed',
      phase: 'done',
      startedMinAgo: 60 * 15,
      durationMin: 27,
      author: lena,
      providerId: PROV.aws,
      rating: { tenant: true, global: true },
    },
  ]
  const seeded = specs.map((spec, i) => {
    const run = buildRun(spec)
    const live = buildLive(run, spec, 200 + i)
    seedLive(run, live, 200 + i)
    return { run, live }
  })
  return {
    tenant,
    members: membersFor(olga, [lena]),
    invites: [],
    tokens: [],
    settings: DEFAULT_SETTINGS,
    providers: providersFixture.slice(1, 2),
    quotas: quotasFor(),
    webhooks: [],
    deliveries: {},
    runs: seeded.map((s) => s.run),
    runLive: Object.fromEntries(seeded.map((s) => [s.run.id, s.live])),
    schedules: [],
    shares: sharesFor('acme'),
    audit: [],
    favorites: new Set(),
  }
}

// ---------- me, users, store seed ----------
export function seed(): Omit<MockStore, 'tenant' | 'roleIn' | 'audit'> {
  const main = tenantMain()
  const acme = tenantAcme()
  const me: Me = {
    id: ADMIN_ID,
    email: 'alex@stroppy.example',
    display_name: 'Alex Morgan',
    is_platform_admin: true,
    tenants: [
      { tenant: main.tenant, role: 'owner', joined_at: daysAgo(90) },
      { tenant: acme.tenant, role: 'admin', joined_at: daysAgo(70) },
    ],
    owned_tenant_id: main.tenant.id,
    preferences: { theme: 'system', timezone: 'Europe/Moscow', default_tenant: 'main' },
    notifications: { run_finished: true, run_failed: true },
    onboarding: { welcome_done: true, tour_done: true },
    created_at: daysAgo(120),
  }
  const adminUsers: Schemas['AdminUser'][] = users.map((u) => ({
    id: u.ref.id,
    email: u.email,
    display_name: u.ref.display_name ?? '',
    is_platform_admin: u.admin,
    admin_source: u.admin ? 'config' : 'db',
    memberships: u.admin ? 2 : 1,
    last_seen_at: hoursAgo(2),
    created_at: daysAgo(120),
  }))
  return {
    version: '0.8.0-mock',
    me,
    users: adminUsers,
    tenants: { main, acme },
    catalog: {
      providers: catalogProviders(),
      examples: examples(),
    },
    system: {
      tenant_creation: 'anyone',
      public_rating_enabled: true,
      examples_enabled: true,
      updated_at: daysAgo(3),
      updated_by: admin,
    },
    adminAudit: [],
    myInvites: [],
    personalTokens: [
      {
        id: 'tok-1',
        name: 'CI token',
        prefix: 'stc_ab12',
        kind: 'personal',
        tenant: { id: main.tenant.id, name: main.tenant.name },
        role: 'member',
        owner: admin,
        expires_at: null,
        last_used_at: hoursAgo(5),
        created_at: daysAgo(10),
      },
    ],
  }
}
