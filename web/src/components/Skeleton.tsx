import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  line: css({
    height: theme.spacing(1.25),
    borderRadius: theme.shape.radius.default,
    background: `linear-gradient(90deg, ${theme.colors.background.secondary} 25%, ${theme.colors.action.hover} 50%, ${theme.colors.background.secondary} 75%)`,
    backgroundSize: '200% 100%',
    animation: 'st-shimmer 1.5s ease-in-out infinite',
    '@keyframes st-shimmer': {
      from: { backgroundPosition: '200% 0' },
      to: { backgroundPosition: '-200% 0' },
    },
    '@media (prefers-reduced-motion: reduce)': { animation: 'none' },
  }),
  title: css({ height: theme.spacing(3.5), width: '40%' }),
  subtitle: css({ width: '25%' }),
  block: css({ height: theme.spacing(20) }),
  page: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1.5),
  }),
  head: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1),
    marginBottom: theme.spacing(2),
  }),
})

// A placeholder line where text will be, so the page keeps its shape while
// it loads.
export function SkeletonLine({ width, className }: { width?: string; className?: string }) {
  const styles = useStyles2(getStyles)
  return <div aria-hidden className={cx(styles.line, className)} style={{ width }} />
}

// The outline of content still loading under a header that is already shown.
export function ContentSkeleton() {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.page} role="status" aria-label={t('common.misc.loading')}>
      <SkeletonLine width="70%" />
      <SkeletonLine width="55%" />
      <SkeletonLine width="62%" />
      <SkeletonLine className={styles.block} />
    </div>
  )
}

// The outline of a whole page that is still loading: its title and subtitle
// over the content, in place of a bare "Loading…".
export function PageSkeleton() {
  const styles = useStyles2(getStyles)
  return (
    <div>
      <div className={styles.head}>
        <SkeletonLine className={styles.title} />
        <SkeletonLine className={styles.subtitle} />
      </div>
      <ContentSkeleton />
    </div>
  )
}
