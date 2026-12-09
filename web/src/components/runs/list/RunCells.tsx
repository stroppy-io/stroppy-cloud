import type { Run } from '@api/types'
import { useDensity } from '@components/DataTable/prefs'
import { RelativeTime } from '@components/RelativeTime'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Tooltip, useStyles2 } from '@grafana/ui'
import { durationSeconds, formatDuration } from '@helpers/format'
import { queueText } from '@helpers/queue'
import { formatClock } from '@helpers/time'
import { useNow } from '@hooks/useNow'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

// The time cell of the runs table (web/docs/tables-guide.md §14): a pure view
// over a `Run`; the column definitions in `RunListPage` only place it.

const getStyles = (theme: GrafanaTheme2) => ({
  time: css({ display: 'flex', flexDirection: 'column', minWidth: 0 }),
  timeSub: css({
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'nowrap',
    overflow: 'hidden',
    textOverflow: 'ellipsis',
  }),
  eta: css({ color: theme.colors.info.text }),
  late: css({ color: theme.colors.warning.text }),
})

// «Время»: start over (running) time left / (finished) finish · duration.
export function RunTimeCell({ run }: { run: Run }) {
  const styles = useStyles2(getStyles)
  const density = useDensity()
  const { t } = useTranslation()
  const running = run.status === 'running' || run.status === 'cancelling'
  const now = useNow(1000, running)
  const start = run.started_at ?? undefined
  if (run.queue)
    return (
      <Tooltip content={queueText(run.queue)}>
        <span className={styles.timeSub}>
          {t('runs.list.queued')} · {t('runs.queue.position', { position: run.queue.position })}
        </span>
      </Tooltip>
    )
  if (run.status === 'pending')
    return <span className={styles.timeSub}>{t('runs.list.queued')}</span>
  // Cancelled (or failed) while still queued: it never got machines.
  if (!start) return <span className={styles.timeSub}>{t('runs.list.notStarted')}</span>

  let sub: ReactNode
  if (running) {
    const eta = (run.summary as { expected_finish_at?: string | null } | undefined)
      ?.expected_finish_at
    const left = eta ? (new Date(eta).getTime() - now) / 1000 : undefined
    const elapsed = (now - new Date(start).getTime()) / 1000
    sub =
      left === undefined ? (
        t('runs.list.elapsed', { time: formatDuration(elapsed) })
      ) : left > 0 ? (
        <span className={styles.eta}>
          {t('runs.list.remaining', { time: formatDuration(left) })}
        </span>
      ) : (
        <span className={styles.late}>
          {t('runs.list.overdue', { time: formatDuration(-left) })}
        </span>
      )
  } else {
    const dur = durationSeconds(run.duration)
    sub = [
      run.finished_at
        ? t('runs.list.finishedAt', { time: formatClock(run.finished_at) })
        : undefined,
      dur !== undefined ? formatDuration(dur) : undefined,
    ]
      .filter(Boolean)
      .join(' · ')
  }
  return (
    <div className={styles.time}>
      <RelativeTime value={start} />
      {density !== 'compact' && sub && <span className={cx(styles.timeSub)}>{sub}</span>}
    </div>
  )
}
