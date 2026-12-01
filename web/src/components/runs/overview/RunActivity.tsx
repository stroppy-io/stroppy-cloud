import type { ProgressSource, Run } from '@api/types'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Stack, Text, Tooltip, useStyles2 } from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { activeSources, sourceRatio } from '@helpers/run-activity'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  panel: css({
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    padding: theme.spacing(2),
  }),
  row: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(0.5), minWidth: 0 }),
  head: css({ display: 'flex', alignItems: 'baseline', gap: theme.spacing(1), flexWrap: 'wrap' }),
  name: css({ minWidth: 0, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }),
  count: css({ marginLeft: 'auto', fontVariantNumeric: 'tabular-nums' }),
  bar: css({
    height: 4,
    borderRadius: theme.shape.radius.pill,
    background: theme.colors.background.secondary,
    overflow: 'hidden',
  }),
  fill: css({ height: '100%', background: theme.colors.info.main, transition: 'width 0.6s ease' }),
})

// RunActivity shows what stroppy is actually doing right now (6.5.0 native
// progress): the active step and its named activity — a table being loaded,
// a query being run — with the work done against its total. It replaces the
// bare percent with real work while the workload runs.
export function RunActivity({ run }: { run: Run }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const sources = activeSources(run.summary?.native_progress)
  if (run.status !== 'running' || run.phase !== 'workload' || sources.length === 0) return null
  return (
    <section className={styles.panel} aria-label={t('runs.activity.title')}>
      <Stack direction="column" gap={1.5}>
        <Text variant="h6">{t('runs.activity.title')}</Text>
        {sources.map((s) => (
          <ActivityRow key={sourceKey(s)} source={s} />
        ))}
      </Stack>
    </section>
  )
}

function sourceKey(s: ProgressSource): string {
  return `${s.step}/${s.worker ?? 0}/${s.unit}/${s.activity ?? ''}`
}

function ActivityRow({ source }: { source: ProgressSource }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const ratio = sourceRatio(source)
  const unit = t(`runs.activity.units.${source.unit}`, { defaultValue: source.unit })
  const done = formatMetric(source.current, 'count')
  const total = source.total === undefined ? undefined : formatMetric(source.total, 'count')
  const label = source.activity ? `${source.step} · ${source.activity}` : source.step
  return (
    <div className={styles.row}>
      <div className={styles.head}>
        <Tooltip content={label}>
          <span className={styles.name}>
            <Text variant="bodySmall">{label}</Text>
          </span>
        </Tooltip>
        <span className={styles.count}>
          <Text variant="bodySmall" color="secondary">
            {total === undefined
              ? t('runs.activity.countUnknown', { done, unit })
              : t('runs.activity.count', { done, total, unit })}
          </Text>
        </span>
      </div>
      {ratio !== undefined && (
        <div
          className={styles.bar}
          role="progressbar"
          aria-valuenow={Math.round(ratio * 100)}
          aria-valuemin={0}
          aria-valuemax={100}
        >
          <div className={styles.fill} style={{ width: `${Math.round(ratio * 100)}%` }} />
        </div>
      )}
    </div>
  )
}
