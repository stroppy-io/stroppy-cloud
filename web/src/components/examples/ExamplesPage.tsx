import { meQueries } from '@api/queries/me'
import { exampleQueries } from '@api/queries/results'
import type { Example } from '@api/types'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { ContentSkeleton } from '@components/Skeleton'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Alert, Button, EmptyState, Icon, RadioButtonGroup, Select, useStyles2 } from '@grafana/ui'
import { useMe } from '@hooks/useMe'
import { useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloneModal } from './CloneModal'
import { ExampleGroups } from './ExampleGroups'
import { type ExamplesSearch, galleryRows, USES } from './example-model'
import { QuickRunModal } from './QuickRunModal'

const getStyles = (theme: GrafanaTheme2) => ({
  filters: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1.5),
    flexWrap: 'wrap',
    marginBottom: theme.spacing(2),
  }),
})

// The gallery of examples: tests of the shipped packages under inputs that
// start as they are. Each is saved as a preset of a tenant or launched as is.
export function ExamplesPage({
  search,
  onSearchChange,
}: {
  search: ExamplesSearch
  onSearchChange: (next: Partial<ExamplesSearch>) => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const me = useMe()
  const config = useQuery(meQueries.publicConfig())
  const enabled = config.data?.examples_enabled ?? true
  const list = useQuery(exampleQueries.list())
  const [clone, setClone] = useState<Example>()
  const [quick, setQuick] = useState<Example>()
  const defaultSlug = search.tenant ?? me.preferences.default_tenant ?? me.tenants[0]?.tenant.slug
  const rows = list.data?.data ?? []
  const shown = galleryRows(rows, search)
  // One option per package the gallery ships examples of.
  const packOptions = useMemo(
    () =>
      [...new Set(rows.map((row) => row.pack))]
        .sort()
        .map((pack) => ({ value: pack, label: pack })),
    [rows]
  )
  const filtered = !!search.use || !!search.pack

  return (
    <Page width="wide" fill>
      <PageHeader title={t('examples.title')} subtitle={t('examples.subtitle')} icon="book-open" />
      {config.isSuccess && !enabled && <Alert severity="info" title={t('examples.disabled')} />}
      <div className={styles.filters}>
        <RadioButtonGroup<string>
          value={search.use ?? ''}
          onChange={(v) => onSearchChange({ use: USES.find((use) => use === v) })}
          options={[
            { value: '', label: t('examples.filters.all') },
            ...USES.map((use) => ({ value: use, label: t(`examples.uses.${use}`) })),
          ]}
          aria-label={t('examples.filters.use')}
        />
        <Select
          width={28}
          isClearable
          placeholder={t('examples.filters.anyPack')}
          options={packOptions}
          value={search.pack ?? null}
          onChange={(o) => onSearchChange({ pack: o?.value })}
          aria-label={t('examples.filters.pack')}
        />
      </div>
      <PageFill scroll>
        {list.isPending ? (
          <ContentSkeleton />
        ) : shown.length === 0 ? (
          <EmptyState
            variant="not-found"
            message={filtered ? t('examples.empty.title') : t('examples.empty.none')}
            image={<Icon name="book-open" size="xxxl" />}
            button={
              filtered ? (
                <Button
                  variant="secondary"
                  icon="times"
                  onClick={() => onSearchChange({ use: undefined, pack: undefined })}
                >
                  {t('common.empty.clearFilters')}
                </Button>
              ) : undefined
            }
          />
        ) : (
          <ExampleGroups
            examples={shown}
            actions={(e) => (
              <>
                <Button
                  size="sm"
                  variant="secondary"
                  icon="play"
                  disabled={!enabled}
                  onClick={() => setQuick(e)}
                >
                  {t('examples.actions.quickRun')}
                </Button>
                <Button
                  size="sm"
                  variant="secondary"
                  fill="text"
                  icon="save"
                  disabled={!enabled}
                  onClick={() => setClone(e)}
                >
                  {t('examples.actions.clone')}
                </Button>
              </>
            )}
          />
        )}
      </PageFill>
      {clone && (
        <CloneModal
          example={clone}
          tenants={me.tenants}
          defaultSlug={defaultSlug}
          onClose={() => setClone(undefined)}
        />
      )}
      {quick && (
        <QuickRunModal
          example={quick}
          tenants={me.tenants}
          defaultSlug={defaultSlug}
          onClose={() => setQuick(undefined)}
        />
      )}
    </Page>
  )
}
