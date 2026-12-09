import { meQueries } from '@api/queries/me'
import { exampleQueries } from '@api/queries/results'
import type { Example } from '@api/types'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Alert,
  Button,
  EmptyState,
  Icon,
  LoadingPlaceholder,
  RadioButtonGroup,
  Select,
  useStyles2,
} from '@grafana/ui'
import { dbLabel } from '@helpers/format'
import { useMe } from '@hooks/useMe'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CloneModal } from './CloneModal'
import { ExampleCard } from './ExampleCard'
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
  grid: css({
    display: 'grid',
    gridTemplateColumns: 'repeat(auto-fill, minmax(440px, 1fr))',
    gap: theme.spacing(2),
    alignItems: 'stretch',
    paddingBottom: theme.spacing(2),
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
  const engineOptions = [...new Set(rows.map((row) => row.db_kind))].sort().map((kind) => ({
    value: kind,
    label: dbLabel(kind, undefined),
  }))
  const engineTitle = (kind: string) => dbLabel(kind, undefined)
  const filtered = !!search.use || !!search.db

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
        <Select<Example['db_kind']>
          width={28}
          isClearable
          placeholder={t('examples.filters.anyDb')}
          options={engineOptions}
          value={search.db ?? null}
          onChange={(o) => onSearchChange({ db: o?.value })}
          aria-label={t('examples.filters.db')}
        />
      </div>
      <PageFill scroll>
        {list.isPending ? (
          <LoadingPlaceholder text={t('common.misc.loading')} />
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
                  onClick={() => onSearchChange({ use: undefined, db: undefined })}
                >
                  {t('common.empty.clearFilters')}
                </Button>
              ) : undefined
            }
          />
        ) : (
          <div className={styles.grid}>
            {shown.map((e) => (
              <ExampleCard
                key={e.id}
                example={e}
                engine={engineTitle(e.db_kind ?? '')}
                enabled={enabled}
                onSave={() => setClone(e)}
                onRun={() => setQuick(e)}
              />
            ))}
          </div>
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
