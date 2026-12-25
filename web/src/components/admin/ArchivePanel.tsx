import type { Schemas } from '@api/types'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Icon, Text, useStyles2 } from '@grafana/ui'
import { formatBytes } from '@helpers/format'
import { useTranslation } from 'react-i18next'

type Archive = Schemas['AdminArchive']
type Level = Schemas['ArchiveLevel']

const getStyles = (theme: GrafanaTheme2) => ({
  root: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(1.5) }),
  note: css({ display: 'flex', gap: theme.spacing(1), alignItems: 'flex-start' }),
  stores: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(1) }),
  store: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(0.5) }),
  head: css({
    display: 'flex',
    justifyContent: 'space-between',
    gap: theme.spacing(1),
    fontVariantNumeric: 'tabular-nums',
  }),
  bar: css({
    height: 4,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
    overflow: 'hidden',
  }),
  ok: css({ height: '100%', background: theme.colors.success.main }),
  warning: css({ height: '100%', background: theme.colors.warning.main }),
  full: css({ height: '100%', background: theme.colors.error.main }),
  counts: css({
    display: 'flex',
    flexWrap: 'wrap',
    columnGap: theme.spacing(3),
    rowGap: theme.spacing(0.5),
    fontVariantNumeric: 'tabular-nums',
  }),
})

const noteColor: Record<Level, 'secondary' | 'warning' | 'error'> = {
  ok: 'secondary',
  warning: 'warning',
  full: 'error',
}

/** How much telemetry of rated and shared runs is kept for good, and how much room is left. */
export function ArchivePanel({ archive }: { archive: Archive }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const { level } = archive

  return (
    <div className={styles.root}>
      <Text element="h3" variant="h5">
        {t('admin.status.archive.title')}
      </Text>
      <Text color="secondary" variant="bodySmall">
        {t('admin.status.archive.hint')}
      </Text>
      <div className={styles.note}>
        {level !== 'ok' && <Icon name="exclamation-triangle" size="sm" />}
        <Text color={noteColor[level]} variant="bodySmall">
          {t(`admin.status.archive.level.${level}`)}
        </Text>
      </div>
      <div className={styles.stores}>
        {archive.stores.map((store) => {
          const percent = Math.round((store.used_bytes / store.limit_bytes) * 100)
          return (
            <div key={store.signal} className={styles.store}>
              <div className={styles.head}>
                <Text variant="bodySmall">{t(`admin.status.archive.signal.${store.signal}`)}</Text>
                <Text color="secondary" variant="bodySmall">
                  {t('admin.status.archive.usage', {
                    used: formatBytes(store.used_bytes),
                    limit: formatBytes(store.limit_bytes),
                    percent,
                  })}
                </Text>
              </div>
              <div className={styles.bar}>
                <div
                  className={styles[store.level]}
                  style={{ width: `${Math.min(100, percent)}%` }}
                />
              </div>
            </div>
          )
        })}
      </div>
      <div className={styles.counts}>
        <Text variant="bodySmall">
          {t('admin.status.archive.archived')}: {archive.archived}
        </Text>
        <Text variant="bodySmall">
          {t('admin.status.archive.waiting')}: {archive.waiting}
        </Text>
        {archive.failed > 0 && (
          <Text color="warning" variant="bodySmall">
            {t('admin.status.archive.failed')}: {archive.failed}
          </Text>
        )}
      </div>
    </div>
  )
}
