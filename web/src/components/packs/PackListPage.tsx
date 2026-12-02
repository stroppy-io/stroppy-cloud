// The tenant's registry: every package it can see, with the way into the
// editor. A list, not a table: a handful of rows, one action each.
import { packQueries } from '@api/queries/packs'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Badge, Button, LoadingPlaceholder, useStyles2 } from '@grafana/ui'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

export function PackListPage({ slug }: { slug: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const styles = useStyles2(getStyles)
  const list = useQuery(packQueries.list(slug))
  const packs = (list.data?.data ?? [])
    .slice()
    .sort((a, b) => a.owner.localeCompare(b.owner) || a.name.localeCompare(b.name))

  return (
    <Page>
      <PageHeader title={t('packs.list.title')} />
      {list.isPending && <LoadingPlaceholder text={t('common.misc.loading')} />}
      {list.error && <div className={styles.error}>{list.error.message}</div>}
      {list.data && packs.length === 0 && (
        <div className={styles.empty}>{t('packs.list.empty')}</div>
      )}
      <ul className={styles.rows}>
        {packs.map((pkg) => (
          <li key={`${pkg.owner}/${pkg.name}`} className={styles.row}>
            <div>
              <span className={styles.name}>
                {pkg.owner}/{pkg.name}
              </span>
              <Badge
                color="blue"
                text={
                  pkg.scope === 'shared'
                    ? t('packs.list.scope_shared')
                    : t('packs.list.scope_tenant')
                }
              />
            </div>
            <div className={styles.meta}>
              {t('packs.list.latest')} <span className={styles.mono}>{pkg.latest}</span> ·{' '}
              {t('packs.list.versions', { count: pkg.versions.length })}
            </div>
            <Button
              variant="secondary"
              size="sm"
              onClick={() =>
                void navigate({
                  to: '/t/$slug/packs/edit',
                  params: { slug },
                  search: { owner: pkg.owner, name: pkg.name, version: pkg.latest },
                })
              }
            >
              {t('packs.list.edit')}
            </Button>
          </li>
        ))}
      </ul>
    </Page>
  )
}

const getStyles = (theme: GrafanaTheme2) => ({
  rows: css({
    listStyle: 'none',
    margin: 0,
    padding: 0,
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1),
  }),
  row: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(2),
    padding: theme.spacing(1.5, 2),
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
  }),
  name: css({ fontFamily: theme.typography.fontFamilyMonospace, marginRight: theme.spacing(1) }),
  meta: css({
    flex: '1 1 auto',
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  mono: css({ fontFamily: theme.typography.fontFamilyMonospace }),
  empty: css({ color: theme.colors.text.secondary, padding: theme.spacing(2) }),
  error: css({ color: theme.colors.error.text, padding: theme.spacing(2) }),
})
