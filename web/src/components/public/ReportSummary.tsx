import type { SharedRun } from '@api/types'
import { StatusBadge } from '@components/StatusBadge'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Icon, useStyles2 } from '@grafana/ui'
import { formatDuration } from '@helpers/format'
import { wordIn } from '@helpers/pack-texts'
import { formatDateTime } from '@helpers/time'
import { Fragment, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  hero: css({
    marginTop: theme.spacing(3),
    padding: theme.spacing(3),
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    breakInside: 'avoid-page',
  }),
  eyebrow: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    flexWrap: 'wrap',
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  h1: css({
    margin: theme.spacing(1, 0, 0),
    fontSize: theme.typography.h1.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
    lineHeight: 1.2,
    wordBreak: 'break-word',
  }),
  lead: css({
    display: 'grid',
    gridTemplateColumns: 'max-content 1fr',
    columnGap: theme.spacing(2),
    rowGap: theme.spacing(0.5),
    margin: theme.spacing(2, 0, 0),
    fontSize: theme.typography.h5.fontSize,
    lineHeight: 1.4,
    dt: { color: theme.colors.text.secondary },
    dd: { margin: 0 },
  }),
  facts: css({
    display: 'flex',
    gap: theme.spacing(2),
    flexWrap: 'wrap',
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    margin: theme.spacing(1, 0, 3),
  }),
  fact: css({ display: 'inline-flex', gap: theme.spacing(0.5), alignItems: 'center' }),
  metrics: css({
    display: 'grid',
    gridTemplateColumns: 'repeat(4, minmax(0, 1fr))',
    gap: theme.spacing(1.5),
    [theme.breakpoints.down('md')]: { gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' },
  }),
  metric: css({
    padding: theme.spacing(1.5, 2),
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
    minWidth: 0,
  }),
  mLabel: css({
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  }),
  mValue: css({
    fontSize: theme.typography.h2.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
    lineHeight: 1.15,
    fontVariantNumeric: 'tabular-nums',
    marginTop: theme.spacing(0.5),
  }),
  mSub: css({ fontSize: theme.typography.bodySmall.fontSize, color: theme.colors.text.secondary }),
})

// The head of a report: what the run is, how it went, and, for a package
// run, its measures as tiles. `lead` is what was tested, read first.
export function ReportHero({
  run,
  name,
  lead,
  children,
}: {
  run: SharedRun
  name: string
  lead: [label: string, value: string][]
  children?: ReactNode
}) {
  const { t, i18n } = useTranslation()
  const styles = useStyles2(getStyles)
  const title = wordIn(run.title, i18n.language)
  return (
    <header className={styles.hero} id="summary">
      <div className={styles.eyebrow}>
        <span>{t('public.kind.run')}</span>
        <StatusBadge status={run.status} />
      </div>
      <h1 className={styles.h1}>{name}</h1>
      {lead.length > 0 && (
        <dl className={styles.lead}>
          {lead.map(([label, value]) => (
            <Fragment key={label}>
              <dt>{label}</dt>
              <dd>{value}</dd>
            </Fragment>
          ))}
        </dl>
      )}
      <div className={styles.facts}>
        <span className={styles.fact}>
          <Icon name="calendar-alt" size="sm" />
          {formatDateTime(run.started_at)}
        </span>
        <span className={styles.fact}>
          <Icon name="clock-nine" size="sm" />
          {t('public.summary.tookTotal', { duration: formatDuration(run.duration) })}
        </span>
        {run.summary.provider_kind && (
          <span className={styles.fact}>
            <Icon name="cloud" size="sm" />
            {run.summary.provider_kind}
          </span>
        )}
        {title && name !== title && <span className={styles.fact}>{title}</span>}
      </div>
      {children}
    </header>
  )
}

// The numbers a report is read by: each with its name, a line under it
// saying what it counts, and the tiles in rows of four.
export function HeadlineTiles({
  tiles,
}: {
  tiles: { label: string; value: ReactNode; sub?: ReactNode }[]
}) {
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.metrics}>
      {tiles.map((tile) => (
        <div key={tile.label} className={styles.metric}>
          <div className={styles.mLabel}>{tile.label}</div>
          <div className={styles.mValue}>{tile.value}</div>
          {tile.sub && <div className={styles.mSub}>{tile.sub}</div>}
        </div>
      ))}
    </div>
  )
}

// A run of the old path shows what still holds: when it ran, on what
// provider, and how it went. Its measures live in the package pages, which
// this publication predates.
export function ReportSummary({ run, title }: { run: SharedRun; title?: string }) {
  const { t, i18n } = useTranslation()
  const lead: [string, string][] = []
  if (run.summary.provider_profile?.name)
    lead.push([t('common.fields.provider'), run.summary.provider_profile.name])
  return <ReportHero run={run} name={title || wordIn(run.title, i18n.language)} lead={lead} />
}
