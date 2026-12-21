import type { Run, Schemas } from '@api/types'
import { ProgressLine } from '@components/DataTable/cells'
import { HEAD_LINE } from '@components/DataTable/DataTable'
import { MetricSparkline } from '@components/metrics/MetricSparkline'
import { StatusBadge } from '@components/StatusBadge'
import { css, cx } from '@emotion/css'
import { colorManipulator, createDataFrame, FieldType, type GrafanaTheme2 } from '@grafana/data'
import { Icon, useStyles2, useTheme2 } from '@grafana/ui'
import { durationSeconds, formatDuration, formatMetric, unitText } from '@helpers/format'
import { packFailureText } from '@helpers/pack-texts'
import { queueText } from '@helpers/queue'
import { runCaption } from '@helpers/run-caption'
import {
  type InputChip,
  inputChips,
  machinesOf,
  runStages,
  scoreDelta,
  seriesTotal,
  testTitle,
} from '@helpers/run-card'
import { parseTestAddress } from '@helpers/test-address'
import { calendarDays, formatClock, formatDateTime } from '@helpers/time'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { tokens } from '@/kit/tokens'

// The three cells of the run list (web/docs/tables-guide.md): every package
// run the same way, whatever the package. Each cell is a heading line and
// labelled lines under it, so the lines of the three cells stand level.

type TestCard = Schemas['PackTestCard']
type RunCard = Schemas['PackRunCard']
export interface CardOf {
  run: RunCard
  test: TestCard
}

// Roles named in the stand line before the rest fold into «+N roles».
const ROLES_SHOWN = 3

// Status hues are the run's: a parameter never wears one. The object under
// test, the other parts of the system and the scale take the kit's
// categorical hues apart from orange, green, amber and red.
const BLUE = 0
const VIOLET = 3
const CYAN = 5
const PINK = 6
const GRAY = 7

const tint = (color: string, strength: number) =>
  css({
    borderColor: colorManipulator.alpha(color, 0.35 + strength * 0.5),
    '& > span:first-child': {
      background: colorManipulator.alpha(color, 0.08 + strength * 0.22),
      color: colorManipulator.alpha(color, 0.75 + strength * 0.25),
    },
    '&:hover, &:focus-visible': { borderColor: color },
  })

const getStyles = (theme: GrafanaTheme2) => {
  const small = theme.typography.bodySmall.fontSize
  const hues = tokens.series[theme.isDark ? 'dark' : 'light']
  const link = css({
    color: 'inherit',
    textDecoration: 'underline',
    textDecorationColor: theme.colors.border.medium,
    textUnderlineOffset: 3,
    '&:hover, &:focus-visible': {
      color: theme.colors.text.link,
      textDecorationColor: 'currentColor',
    },
  })
  const line = css({
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
    minWidth: 0,
    maxWidth: '100%',
  })
  return {
    grid: css({
      margin: 0,
      display: 'grid',
      gridTemplateColumns: 'max-content minmax(0, 1fr)',
      columnGap: theme.spacing(1.5),
      gridAutoRows: `minmax(${theme.spacing(3.5)}, auto)`,
      alignItems: 'start',
      width: '100%',
      minWidth: 0,
      // A label sits on its value's first line, not in the middle of a tall value.
      '& > dt': {
        fontSize: small,
        color: theme.colors.text.secondary,
        margin: 0,
        paddingBlock: theme.spacing(0.5),
        lineHeight: theme.spacing(2.5),
      },
      '& > dd': {
        margin: 0,
        minWidth: 0,
        minHeight: theme.spacing(3.5),
        paddingBlock: theme.spacing(0.5),
      },
    }),
    // The heading line: the same height in every cell, so the cells stand level.
    // A note that does not fit wraps under it; the line never runs out of its column.
    head: css({
      minHeight: theme.spacing(HEAD_LINE),
      display: 'flex',
      flexWrap: 'wrap',
      alignItems: 'center',
      columnGap: theme.spacing(1),
      minWidth: 0,
    }),
    headLabel: css({ alignSelf: 'center' }),
    // The run's name shortens beside its status instead of dropping under it.
    oneLine: css({ flexWrap: 'nowrap' }),
    wide: css({ gridColumn: '1 / -1' }),
    title: css([
      link,
      line,
      { fontSize: theme.typography.h5.fontSize, color: theme.colors.text.primary },
    ]),
    link,
    line,
    muted: css({ color: theme.colors.text.secondary, fontSize: small }),
    note: css({ color: theme.colors.text.secondary, fontSize: small }),
    reason: css({ fontSize: small, color: theme.colors.error.text, overflowWrap: 'anywhere' }),
    centered: css({ alignSelf: 'center' }),
    chips: css({ display: 'flex', flexWrap: 'wrap', gap: theme.spacing(0.5) }),
    chip: css({
      display: 'inline-flex',
      fontSize: small,
      lineHeight: theme.spacing(2.5),
      borderRadius: theme.shape.radius.default,
      border: `1px solid ${theme.colors.border.medium}`,
      overflow: 'hidden',
      textDecoration: 'none',
      color: theme.colors.text.primary,
      '&:hover, &:focus-visible': { borderColor: theme.colors.text.link },
    }),
    chipKey: css({
      padding: theme.spacing(0, 0.75),
      background: theme.colors.background.secondary,
      color: theme.colors.text.secondary,
    }),
    chipValue: css({
      padding: theme.spacing(0, 0.75),
      fontWeight: theme.typography.fontWeightMedium,
    }),
    subject: css([
      tint(hues[BLUE], 0.6),
      { '& > span:last-child': { fontWeight: theme.typography.fontWeightMedium } },
    ]),
    parts: [CYAN, PINK, GRAY].map((i) => tint(hues[i], 0.3)),
    scale: tint(hues[VIOLET], 0.6),
    stand: css({
      display: 'flex',
      flexWrap: 'wrap',
      alignItems: 'baseline',
      columnGap: theme.spacing(1.5),
      rowGap: theme.spacing(0.25),
    }),
    numbers: css({ fontSize: small, fontVariantNumeric: 'tabular-nums' }),
    roles: css({
      fontSize: small,
      color: theme.colors.text.secondary,
      fontVariantNumeric: 'tabular-nums',
    }),
    role: css({ color: theme.colors.text.primary }),
    more: css({
      marginLeft: theme.spacing(1),
      padding: 0,
      border: 'none',
      background: 'none',
      color: theme.colors.text.link,
      fontSize: small,
      cursor: 'pointer',
      '&:hover': { textDecoration: 'underline' },
    }),
    score: css({
      fontSize: theme.typography.h5.fontSize,
      fontWeight: theme.typography.fontWeightMedium,
      fontVariantNumeric: 'tabular-nums',
    }),
    delta: css({
      fontSize: small,
      textDecoration: 'none',
      '&:hover': { textDecoration: 'underline' },
    }),
    better: css({ color: theme.colors.success.text }),
    worse: css({ color: theme.colors.error.text }),
    same: css({ color: theme.colors.text.secondary }),
    trend: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(0.25) }),
    links: css({
      display: 'flex',
      flexWrap: 'wrap',
      columnGap: theme.spacing(1.5),
      fontSize: small,
    }),
    alert: css({
      display: 'inline-flex',
      alignItems: 'center',
      gap: theme.spacing(0.5),
      color: theme.colors.warning.text,
    }),
    // The stages take the cell's whole width, so their names stay readable on
    // a narrow screen; on a wide one they stop at a readable length.
    progress: css({ width: '100%', maxWidth: theme.spacing(70) }),
  }
}

// A start of today is its clock time; an older one has its date too.
function startText(iso: string, now: number): string {
  return calendarDays(Date.parse(iso), now) === 0 ? formatClock(iso) : formatDateTime(iso)
}

const live = (run: Run) => run.status === 'running' || run.status === 'cancelling'

// The run: its status and name, when and by whom, how far it is, why it ended.
export function RunCell({
  run,
  card,
  slug,
  now,
}: {
  run: Run
  card?: CardOf
  slug: string
  now: number
}) {
  const s = useStyles2(getStyles)
  const { t } = useTranslation()
  const started = run.started_at ?? undefined
  const seconds =
    live(run) && started ? (now - Date.parse(started)) / 1000 : durationSeconds(run.duration)
  const failure = card?.run.failure
  const failed: { title?: string; detail?: string } | undefined = failure
    ? packFailureText(failure, card?.test.texts, t)
    : run.status === 'failed'
      ? { title: runCaption(run, t) }
      : undefined
  const stepWord = (key: string) => card?.test.texts[`steps.${key}`] ?? key
  return (
    <dl className={s.grid}>
      <dd className={cx(s.head, s.oneLine, s.wide)}>
        <StatusBadge status={run.status} label={t(`common.status.${run.status}`)} />
        <Link
          className={s.title}
          to="/t/$slug/runs/$id"
          params={{ slug, id: run.id }}
          title={run.name}
        >
          {run.name}
        </Link>
      </dd>
      <dt>{run.status === 'pending' ? t('runs.card.queued') : t('runs.card.started')}</dt>
      <dd className={s.line}>{startText(started ?? run.created_at, now)}</dd>
      {seconds !== undefined && (
        <>
          <dt>{t('runs.card.duration')}</dt>
          <dd className={s.line}>
            {live(run)
              ? t('runs.card.soFar', { time: formatDuration(seconds) })
              : formatDuration(seconds)}
          </dd>
        </>
      )}
      <dt>{t('runs.card.launchedBy')}</dt>
      <dd className={s.line}>
        {run.author.display_name}
        {' · '}
        <RunSource run={run} slug={slug} />
      </dd>
      {run.queue && (
        <>
          <dt>{t('runs.card.waiting')}</dt>
          <dd className={s.line} title={queueText(run.queue)}>
            {t('runs.queue.position', { position: run.queue.position })} · {queueText(run.queue)}
          </dd>
        </>
      )}
      {live(run) && !run.stand_op && (
        <dd className={cx(s.progress, s.wide)}>
          <ProgressLine
            progress={runStages(
              run,
              card?.test.steps ?? [],
              (p) => t(`runs.card.stage.${p}`),
              stepWord
            )}
          />
        </dd>
      )}
      {failed?.title && (
        <>
          <dt>{t('runs.card.failed')}</dt>
          <dd className={s.reason}>
            {failure?.step && <b>{stepWord(failure.step)}: </b>}
            {failed.title}
            {failed.detail && ` (${failed.detail})`}
          </dd>
        </>
      )}
    </dl>
  )
}

// Where a launch came from: the preset or the schedule it names, else how it
// was started.
function RunSource({ run, slug }: { run: Run; slug: string }) {
  const s = useStyles2(getStyles)
  const { t } = useTranslation()
  const preset = run.pack_spec?.preset_id
  const schedule = run.trigger_ref?.schedule_id
  if (preset)
    return (
      <Link className={s.link} to="/t/$slug/presets/$id" params={{ slug, id: preset }}>
        {t('runs.card.preset')}
      </Link>
    )
  if (schedule)
    return (
      <Link className={s.link} to="/t/$slug/schedules/$id" params={{ slug, id: schedule }}>
        {t('common.trigger.schedule')}
      </Link>
    )
  return <>{t(`common.trigger.${run.trigger}`)}</>
}

function Chip({
  chip,
  className,
  slug,
  runId,
}: {
  chip: InputChip
  className?: string
  slug: string
  runId: string
}) {
  const s = useStyles2(getStyles)
  return (
    <Link
      className={cx(s.chip, className)}
      to="/t/$slug/runs/$id/spec"
      params={{ slug, id: runId }}
      title={`${chip.label}: ${chip.value}`}
    >
      <span className={s.chipKey}>{chip.label}</span>
      <span className={s.chipValue}>{chip.value}</span>
    </Link>
  )
}

// What was run and on what: the test, the system under test, the load and
// the stand with its machines.
export function SetupCell({ run, card, slug }: { run: Run; card?: CardOf; slug: string }) {
  const s = useStyles2(getStyles)
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const address = run.pack && parseTestAddress(run.pack.test)
  const chips =
    card && address
      ? inputChips(card.test, address.key, run.pack_spec?.inputs ?? {}, (v) =>
          t(v ? 'runs.card.yes' : 'runs.card.no')
        )
      : undefined
  const machines = machinesOf(run)
  const roles = open ? machines.roles : machines.roles.slice(0, ROLES_SHOWN)
  const hidden = machines.roles.length - roles.length
  const profile = run.summary?.provider_profile
  const stands = [...new Set(Object.values(run.pack_spec?.stands ?? {}).map((b) => b.stand))]
  return (
    <dl className={s.grid}>
      <dt className={s.headLabel}>{t('runs.card.test')}</dt>
      <dd className={s.head}>
        {address ? (
          <>
            <Link
              className={s.title}
              to="/t/$slug/packs/$owner/$name/$version"
              params={{ slug, owner: address.owner, name: address.name, version: address.line }}
              title={run.pack?.test}
            >
              {card ? testTitle(card.test, address.key) : address.key}
            </Link>
            <span className={s.muted}>
              {address.owner}/{address.name} {address.line}
            </span>
          </>
        ) : (
          <span className={s.muted}>{runCaption(run, t) ?? t('runs.card.noTest')}</span>
        )}
      </dd>
      {chips && chips.system.length > 0 && (
        <>
          <dt>{t('runs.card.facet.system')}</dt>
          <dd className={s.chips}>
            {chips.system.map((chip, i) => (
              <Chip
                key={chip.key}
                chip={chip}
                slug={slug}
                runId={run.id}
                className={i === 0 ? s.subject : s.parts[(i - 1) % s.parts.length]}
              />
            ))}
          </dd>
        </>
      )}
      {chips && chips.scale.length + chips.workload.length > 0 && (
        <>
          <dt>{t('runs.card.facet.workload')}</dt>
          <dd className={s.chips}>
            {chips.scale.map((chip) => (
              <Chip key={chip.key} chip={chip} slug={slug} runId={run.id} className={s.scale} />
            ))}
            {chips.workload.map((chip) => (
              <Chip key={chip.key} chip={chip} slug={slug} runId={run.id} />
            ))}
          </dd>
        </>
      )}
      {(profile || stands.length > 0 || machines.count > 0) && (
        <>
          <dt>{t('runs.card.stand')}</dt>
          <dd className={s.stand}>
            {stands.map((stand) => (
              <Link key={stand} className={s.link} to="/t/$slug/stands" params={{ slug }}>
                {stand}
              </Link>
            ))}
            {profile && stands.length === 0 && (
              <Link className={s.link} to="/t/$slug/settings/providers" params={{ slug }}>
                {profile.name}
              </Link>
            )}
            {machines.count > 0 && (
              <span className={s.numbers}>
                {t('runs.card.machines', { count: machines.count })}
                {machines.vcpu > 0 &&
                  ` · ${t('runs.card.cpuRam', { vcpu: machines.vcpu, ram: machines.ramGb })}`}
              </span>
            )}
            {roles.length > 0 && (
              <span className={s.roles}>
                {roles.map((r, i) => (
                  <span key={r.role}>
                    {i > 0 && ', '}
                    <span className={s.role}>{r.role}</span> {r.count > 1 ? `${r.count}×` : ''}
                    {r.vcpu !== undefined && `${r.vcpu}/${r.ramGb ?? '?'}`}
                  </span>
                ))}
                {hidden > 0 && (
                  <button type="button" className={s.more} onClick={() => setOpen(true)}>
                    {t('runs.card.moreRoles', { count: hidden })}
                  </button>
                )}
              </span>
            )}
          </dd>
        </>
      )}
    </dl>
  )
}

// What the run measured: the test's score against the previous comparable
// run, its series, the alerts and the way to everything the run recorded.
export function ResultsCell({ run, card, slug }: { run: Run; card?: CardOf; slug: string }) {
  const s = useStyles2(getStyles)
  const { t } = useTranslation()
  const score = card?.test.score
  const value = score ? run.summary?.package_measures?.[score.measure]?.value : undefined
  const measures = Object.keys(run.summary?.package_measures ?? {}).length
  const series = seriesTotal(card?.run.series)
  const previous = card?.run.previous
  const delta =
    score && value !== undefined && previous
      ? scoreDelta(value, previous.value, score.better)
      : undefined
  const alerts = run.summary?.pack_alert_count ?? 0

  if (run.status === 'pending' || (run.status === 'cancelled' && !run.started_at))
    return (
      <dl className={s.grid}>
        <dt className={s.headLabel}>{t('runs.card.score')}</dt>
        <dd className={cx(s.head, s.note)}>
          {t(
            run.status === 'pending' ? 'runs.card.queuedNoResults' : 'runs.card.cancelledNoResults'
          )}
        </dd>
      </dl>
    )

  return (
    <dl className={s.grid}>
      <dt className={s.headLabel}>{t('runs.card.score')}</dt>
      <dd className={s.head}>
        {!score ? (
          <span className={s.note}>{t('runs.card.noScoreDeclared')}</span>
        ) : value !== undefined ? (
          <>
            <span className={s.score}>{formatMetric(value, score.unit)}</span>
            {delta && previous && (
              <Link
                className={cx(s.delta, s[delta.trend])}
                to="/t/$slug/compare"
                params={{ slug }}
                search={{ runs: [previous.run_id, run.id] } as never}
                title={t('runs.card.previousTitle')}
              >
                {delta.trend === 'same'
                  ? t('runs.card.samePrevious')
                  : t('runs.card.vsPrevious', {
                      sign: delta.pct > 0 ? '▲' : '▼',
                      pct: Math.abs(delta.pct).toFixed(1),
                    })}
              </Link>
            )}
          </>
        ) : (
          <span className={s.note}>
            {live(run)
              ? series.values.length > 0
                ? `${t('runs.card.whenEnds', { unit: unitText(score.unit) || score.unit })} · ${t(
                    'runs.card.now',
                    {
                      value: formatMetric(series.values[series.values.length - 1], score.unit),
                    }
                  )}`
                : t('runs.card.loadNotStarted')
              : t('runs.card.noScore')}
          </span>
        )}
      </dd>
      {series.values.length > 1 && score && (
        <>
          <dt className={s.centered}>{t('runs.card.trend')}</dt>
          <dd className={s.trend}>
            <TrendLine
              times={series.times}
              values={series.values}
              failed={run.status === 'failed'}
              label={card?.test.texts[`measures.${score.measure}`] ?? score.measure}
            />
          </dd>
        </>
      )}
      <dt>{t('runs.card.alerts')}</dt>
      <dd className={s.line}>
        {alerts > 0 ? (
          <Link
            className={cx(s.link, s.alert)}
            to="/t/$slug/runs/$id/events"
            params={{ slug, id: run.id }}
          >
            <Icon name="exclamation-triangle" size="xs" />
            {t('runs.card.alertsFired', { count: alerts })}
          </Link>
        ) : (
          <span className={s.note}>{t('runs.card.noAlerts')}</span>
        )}
      </dd>
      <dt>{t('runs.card.data')}</dt>
      <dd className={s.links}>
        {measures > 0 ? (
          <Link className={s.link} to="/t/$slug/runs/$id/results" params={{ slug, id: run.id }}>
            {run.status === 'failed'
              ? t('runs.card.partial', { measures: t('runs.card.measures', { count: measures }) })
              : t('runs.card.measures', { count: measures })}
          </Link>
        ) : (
          <span className={s.note}>{t('runs.card.noMeasures')}</span>
        )}
        <Link className={s.link} to="/t/$slug/runs/$id/metrics" params={{ slug, id: run.id }}>
          {t('runs.tabs.metrics')}
        </Link>
        <Link className={s.link} to="/t/$slug/runs/$id/logs" params={{ slug, id: run.id }}>
          {t('runs.tabs.logs')}
        </Link>
      </dd>
    </dl>
  )
}

function TrendLine({
  times,
  values,
  failed,
  label,
}: {
  times: number[]
  values: number[]
  failed: boolean
  label: string
}) {
  const s = useStyles2(getStyles)
  const theme = useTheme2()
  const frame = createDataFrame({
    fields: [
      { name: 'time', type: FieldType.time, values: times },
      { name: label, type: FieldType.number, values },
    ],
  })
  return (
    <>
      <MetricSparkline
        frame={frame}
        width={200}
        height={28}
        label={label}
        color={failed ? theme.colors.error.main : undefined}
      />
      <span className={s.muted}>{label}</span>
    </>
  )
}
