import { packQueries } from '@api/queries/packs'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { Combobox } from '@components/Combobox'
import { KeyValueList } from '@components/KeyValueList'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Badge, Button, LoadingPlaceholder, useStyles2 } from '@grafana/ui'
import { wordIn } from '@helpers/pack-texts'
import { formatDateTime } from '@helpers/time'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PartsList } from './PartsList'

const getStyles = (theme: GrafanaTheme2) => ({
  body: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(3), maxWidth: '75ch' }),
  about: css({ margin: 0 }),
})

// One release of a package: what the part does, the packages it uses and
// its files. A package is not run: tests are.
export function PackReleasePage({
  slug,
  owner,
  name,
  version,
}: {
  slug: string
  owner: string
  name: string
  version: string
}) {
  const { t, i18n } = useTranslation()
  const styles = useStyles2(getStyles)
  const navigate = useNavigate()
  const versions = useQuery(packQueries.detail(slug, owner, name)).data?.versions
  const release = useQuery(packQueries.release(slug, owner, name, version))
  const pkg = release.data
  if (release.isError)
    return (
      <Page width="wide">
        <ErrorState error={release.error} onRetry={() => void release.refetch()} />
      </Page>
    )
  if (!pkg)
    return (
      <Page width="wide">
        <LoadingPlaceholder text={t('common.misc.loading')} />
      </Page>
    )
  const about = wordIn(pkg.about, i18n.language)
  return (
    <Page width="wide" fill>
      <PageHeader
        icon="layers-alt"
        title={wordIn(pkg.title, i18n.language) || name}
        subtitle={`${owner}/${name}`}
        badge={pkg.yanked && <Badge color="orange" text={t('packs.release.yanked')} />}
        actions={
          <>
            <Combobox
              aria-label={t('packs.list.columns.versions')}
              width={16}
              value={version}
              options={(versions ?? [pkg]).map((v) => ({ value: v.version, label: v.version }))}
              onChange={(v) =>
                void navigate({
                  to: '/t/$slug/packs/$owner/$name/$version',
                  params: { slug, owner, name, version: v.value },
                })
              }
            />
            <Button
              variant="secondary"
              icon="brackets-curly"
              onClick={() =>
                void navigate({
                  to: '/t/$slug/packs/edit',
                  params: { slug },
                  search: { owner, name, version },
                })
              }
            >
              {t('packs.list.edit')}
            </Button>
          </>
        }
      />
      <PageFill scroll>
        <div className={styles.body}>
          {about && <p className={styles.about}>{about}</p>}
          <PartsList slug={slug} release={pkg} title={t('packs.release.parts')} />
          <KeyValueList
            items={[
              { label: t('packs.release.published'), value: formatDateTime(pkg.created_at) },
              { label: t('packs.release.files'), value: Object.keys(pkg.files).sort().join(', ') },
            ]}
          />
        </div>
      </PageFill>
    </Page>
  )
}
