import { keys } from '@api/queries/keys'
import {
  type PackQuery,
  type PackQueryCatalog,
  tenantQueryMutations,
  tenantQueryQueries,
} from '@api/queries/tenant-queries'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { Combobox } from '@components/Combobox'
import { Dash } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import { ContentSkeleton } from '@components/Skeleton'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Box,
  Button,
  ConfirmModal,
  IconButton,
  InlineField,
  MultiCombobox,
  RadioButtonGroup,
  Select,
  Stack,
  Tab,
  TabsBar,
  Text,
  useStyles2,
} from '@grafana/ui'
import { formatMetric, unitText } from '@helpers/format'
import { formatDateTime } from '@helpers/time'
import { usePackDictionaries } from '@hooks/usePackDictionaries'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { TFunction } from 'i18next'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  AGGREGATES,
  dimensionOptions,
  type Filter,
  filtersOf,
  maxFilters,
  measureKey,
  measureLabel,
  measureOptions,
  type QuerySearch,
  releaseOf,
  specOf,
  WINDOWS,
  withFilter,
  withoutFilter,
} from './query-model'
import { SaveQueryModal } from './SaveQueryModal'

// One answer row: the runs that were the same under the query's columns.
type ResultRow = {
  key: Record<string, string>
  value: number
  median: number
  runs: number
  last_run_at: string
  run_id: string
}

// A measure with the test that recorded it, as the builder names it.
// The title of a dimension: the platform's facts have words, a label or an
// input is named by its kind and its key.
export function dimensionTitle(t: TFunction, dimension: string): string {
  const [kind, key] = dimension.split('.')
  if (key) return `${t(`queries.dimensionKinds.${kind}`)}: ${key}`
  return t(`queries.dimensions.${dimension}`)
}

const getStyles = (theme: GrafanaTheme2) => ({
  // One number answers the question: it reads first, its facts under it.
  answer: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1),
    padding: theme.spacing(2, 3),
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
  }),
  value: css({
    fontSize: theme.typography.h1.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
    lineHeight: theme.typography.h1.lineHeight,
    fontVariantNumeric: 'tabular-nums',
  }),
  measures: css({
    display: 'grid',
    gridTemplateColumns: `repeat(auto-fill, minmax(${theme.spacing(28)}, 1fr))`,
    gap: theme.spacing(1.5),
  }),
  // A measure to start from: what it is, which test records it, how much.
  measure: css({
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'flex-start',
    gap: theme.spacing(0.5),
    padding: theme.spacing(1.5, 2),
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
    color: 'inherit',
    font: 'inherit',
    textAlign: 'left',
    cursor: 'pointer',
    '&:hover': { borderColor: theme.colors.border.strong },
    '&:focus-visible': {
      outline: `${theme.spacing(0.25)} solid ${theme.colors.primary.main}`,
      outlineOffset: theme.spacing(0.25),
    },
  }),
})

// The tenant's queries: a builder over the results its runs recorded, the
// answer, and the saved ones. The address is the query — a measure, the
// runs' window, the columns and the filters — so a question is shared by
// its link.
export function QueriesPage({
  slug,
  search,
  onSearchChange,
}: {
  slug: string
  search: QuerySearch
  onSearchChange: (next: Partial<QuerySearch>) => void
}) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { can } = useTenant()
  const client = useQueryClient()
  const navigate = useNavigate()
  const writable = can('run')
  const [saving, setSaving] = useState(false)
  const [doomed, setDoomed] = useState<PackQuery>()

  const measures = useQuery(tenantQueryQueries.measures(slug))
  const savedList = useQuery(tenantQueryQueries.list(slug))
  // The saved query the address names, for its name when it is saved again.
  const saved = useQuery({
    ...tenantQueryQueries.saved(slug, search.id ?? ''),
    enabled: !!search.id,
  })
  const spec = useMemo(() => specOf(search), [search])
  const filters = useMemo(() => filtersOf(search.filter), [search.filter])
  // The builder offers what the measure's rows carry under the columns and
  // the filters as they stand.
  const look = useMemo(
    () => ({
      measure: search.measure ?? '',
      test: search.test ?? '',
      window: search.window,
      dimensions: [...new Set([...search.rows, ...filters.map((f) => f.dimension)])],
    }),
    [search.measure, search.test, search.window, search.rows, filters]
  )
  const catalog = useQuery({
    ...tenantQueryQueries.catalog(slug, look),
    enabled: !!search.measure && !search.saved,
  })
  const answer = useQuery({
    ...tenantQueryQueries.execute(slug, spec),
    enabled: !!spec && !search.saved,
  })

  const refresh = () => client.invalidateQueries({ queryKey: [...keys.t(slug), 'queries'] })
  const remove = useMutation({
    mutationFn: (query: PackQuery) => tenantQueryMutations.remove(slug, query.id),
    onSuccess: async () => {
      await refresh()
      setDoomed(undefined)
    },
    onError: (e) => toast.error(e),
  })

  const recorded = measures.data?.data ?? []
  const releases = usePackDictionaries(slug, recorded.map(releaseOf))
  const options = measureOptions(recorded, releases)
  // A saved query or the address names a measure by keys; its words come from
  // the release the measure was last recorded with.
  const labelOf = useCallback(
    (measure: string, test: string | undefined) =>
      measureLabel(
        measure,
        test,
        recorded
          .filter((m) => m.measure === measure && m.test === (test ?? ''))
          .map((m) => releases.get(releaseOf(m)))[0]
      ),
    [recorded, releases]
  )
  const dimensions = dimensionOptions(catalog.data)
  const unit = answer.data?.unit
  const resultColumns = useMemo<DataTableColumn<ResultRow>[]>(
    () =>
      [
        ...(answer.data?.columns ?? []).map((dimension) =>
          col.custom<ResultRow>({
            id: `key:${dimension}`,
            header: dimensionTitle(t, dimension),
            minWidth: 140,
            cell: (row) => row.key[dimension] ?? <Dash />,
          })
        ),
        col.custom<ResultRow>({
          id: 'value',
          header: t(`queries.aggregates.${search.aggregate}`),
          width: 140,
          cell: (row) => formatMetric(row.value, unit),
        }),
        col.custom<ResultRow>({
          id: 'median',
          header: t('queries.result.median'),
          width: 140,
          cell: (row) => formatMetric(row.median, unit),
        }),
        col.number<ResultRow>({
          id: 'runs',
          header: t('queries.result.runs'),
          value: (row) => row.runs,
          width: 100,
        }),
        col.custom<ResultRow>({
          id: 'last',
          header: t('queries.result.lastRun'),
          width: 180,
          cell: (row) => formatDateTime(row.last_run_at),
        }),
        col.custom<ResultRow>({
          id: 'run',
          header: t('queries.result.run'),
          width: 120,
          cell: (row) => (
            <AppLink to="/t/$slug/runs/$id" params={{ slug, id: row.run_id }}>
              {t(
                search.aggregate === 'median' ? 'queries.result.closest' : 'queries.result.openRun'
              )}
            </AppLink>
          ),
        }),
      ].filter((column) => column.id !== 'median' || search.aggregate !== 'median'),
    [answer.data?.columns, unit, t, slug, search.aggregate]
  )

  const savedColumns = useMemo<DataTableColumn<PackQuery>[]>(
    () => [
      col.identity<PackQuery>({
        id: 'name',
        header: t('queries.saved.name'),
        render: (query) => ({
          title: query.name,
          subtitle: query.description || undefined,
          link: { to: '/t/$slug/queries', params: { slug }, search: { id: query.id } },
        }),
      }),
      col.text<PackQuery>({
        id: 'measure',
        header: t('queries.form.measure'),
        value: (query) => labelOf(query.spec.measure, query.spec.test),
      }),
      col.text<PackQuery>({
        id: 'shape',
        header: t('queries.form.aggregate'),
        value: (query) =>
          `${t(`queries.aggregates.${query.spec.aggregate}`)} · ${t(`queries.windows.${query.spec.window}`)}`,
      }),
      col.time<PackQuery>({
        id: 'updated',
        header: t('queries.saved.updated'),
        value: (query) => query.updated_at,
      }),
      col.actions<PackQuery>({
        title: (query) => query.name,
        actions: (query) => [
          {
            key: 'delete',
            label: t('common.actions.delete'),
            icon: 'trash-alt',
            destructive: true,
            disabled: !writable,
            disabledReason: t('queries.readOnly'),
            onClick: () => setDoomed(query),
          },
        ],
      }),
    ],
    [t, slug, writable, labelOf]
  )
  const savedPrefs = useTablePrefs('query-saved', savedColumns)

  const used = new Set(filters.map((filter) => filter.dimension))
  const spare = dimensions.filter((dimension) => !used.has(dimension.value))
  const nextDimension = spare.find(({ value }) => value === 'provider') ?? spare[0]
  const rows = answer.data?.rows ?? []

  const single = rows.length === 1 && !search.rows.length ? rows[0] : undefined
  const choose = (value?: string) => {
    // Another measure has other columns and filters.
    const picked = options.find((candidate) => candidate.value === value)?.measure
    onSearchChange({ measure: picked?.measure, test: picked?.test, rows: [], filter: [] })
  }

  return (
    <Page width="wide" fill>
      <PageHeader
        icon="chart-line"
        title={t('queries.title')}
        subtitle={saved.data?.name ?? t('queries.subtitle')}
        actions={
          writable &&
          spec &&
          !search.saved && (
            <Button icon="save" onClick={() => setSaving(true)}>
              {t('queries.save')}
            </Button>
          )
        }
      />
      <TabsBar>
        <Tab
          label={t('queries.form.title')}
          active={!search.saved}
          onChangeTab={() => onSearchChange({ saved: undefined })}
        />
        <Tab
          label={t('queries.saved.title')}
          active={!!search.saved}
          onChangeTab={() => onSearchChange({ saved: true })}
        />
      </TabsBar>
      <PageFill scroll>
        <Box paddingTop={2}>
          {!search.saved ? (
            <Stack direction="column" gap={2}>
              <Box backgroundColor="secondary" padding={2} borderRadius="default">
                <Stack direction="column" gap={1}>
                  <Stack alignItems="center" wrap="wrap" gap={2}>
                    <div style={{ flex: '1 1 20rem', minWidth: 0 }}>
                      <Combobox
                        aria-label={t('queries.form.measure')}
                        isClearable
                        placeholder={t('queries.form.pickMeasure')}
                        value={
                          search.measure
                            ? measureKey({ measure: search.measure, test: search.test ?? '' })
                            : null
                        }
                        options={options}
                        loading={measures.isPending}
                        onChange={(option) => choose(option?.value)}
                      />
                    </div>
                    <InlineField label={t('queries.form.aggregate')}>
                      <RadioButtonGroup
                        value={search.aggregate}
                        options={AGGREGATES.map((value) => ({
                          value,
                          label: t(`queries.aggregates.${value}`),
                        }))}
                        onChange={(aggregate) => onSearchChange({ aggregate })}
                      />
                    </InlineField>
                    <InlineField label={t('queries.form.window')}>
                      <Select
                        aria-label={t('queries.form.window')}
                        width={16}
                        options={WINDOWS.map((value) => ({
                          value,
                          label: t(`queries.windows.${value}`),
                        }))}
                        value={search.window}
                        onChange={(option) => {
                          if (option?.value) onSearchChange({ window: option.value })
                        }}
                      />
                    </InlineField>
                  </Stack>
                  {spec && (
                    <Stack alignItems="center" wrap="wrap" gap={2}>
                      <div style={{ flex: '1 1 20rem' }}>
                        <MultiCombobox
                          aria-label={t('queries.form.columns')}
                          placeholder={t('queries.form.columnsHint')}
                          value={search.rows}
                          options={dimensions.map((dimension) => ({
                            value: dimension.value,
                            label: dimensionTitle(t, dimension.value),
                            description: t(`queries.dimensionKinds.${dimension.group}`),
                          }))}
                          loading={catalog.isPending}
                          onChange={(picked) =>
                            onSearchChange({ rows: picked.map((option) => option.value) })
                          }
                        />
                      </div>{' '}
                      {filters.map((filter) => (
                        <FilterRow
                          key={filter.dimension}
                          filter={filter}
                          catalog={catalog.data}
                          dimensions={dimensions.filter(
                            ({ value }) => value === filter.dimension || !used.has(value)
                          )}
                          onChange={(next) =>
                            onSearchChange(withFilter(search, next, filter.dimension))
                          }
                          onRemove={() => onSearchChange(withoutFilter(search, filter.dimension))}
                        />
                      ))}
                      <div>
                        <Button
                          size="sm"
                          variant="secondary"
                          icon="plus"
                          disabled={
                            !search.measure || !nextDimension || filters.length >= maxFilters
                          }
                          onClick={() => {
                            if (nextDimension)
                              onSearchChange(
                                withFilter(search, { dimension: nextDimension.value, values: [] })
                              )
                          }}
                        >
                          {t('queries.form.addFilter')}
                        </Button>
                      </div>
                    </Stack>
                  )}
                  {catalog.isError && (
                    <ErrorState
                      error={catalog.error}
                      compact
                      onRetry={() => void catalog.refetch()}
                    />
                  )}
                  {measures.isError && (
                    <ErrorState
                      error={measures.error}
                      compact
                      onRetry={() => void measures.refetch()}
                    />
                  )}
                </Stack>
              </Box>
              <Stack direction="column" gap={2}>
                {!search.measure ? (
                  measures.isPending ? (
                    <ContentSkeleton />
                  ) : measures.isError ? null : !options.length ? (
                    <Text color="secondary">{t('queries.form.noMeasures')}</Text>
                  ) : (
                    <>
                      <SectionTitle>{t('queries.form.available')}</SectionTitle>
                      <div className={styles.measures}>
                        {options.slice(0, 12).map((o) => (
                          <button
                            type="button"
                            key={o.value}
                            className={styles.measure}
                            onClick={() => choose(o.value)}
                          >
                            <Text weight="medium">{o.words.measure}</Text>
                            <Text color="secondary" variant="bodySmall">
                              {[o.words.test, unitText(o.measure.unit)].filter(Boolean).join(' · ')}
                            </Text>
                            <Text color="secondary" variant="bodySmall">
                              {t('queries.form.rows', { count: o.measure.rows })}
                            </Text>
                          </button>
                        ))}
                      </div>
                    </>
                  )
                ) : answer.isPending ? (
                  <ContentSkeleton />
                ) : answer.isError ? (
                  <ErrorState error={answer.error} onRetry={() => void answer.refetch()} compact />
                ) : !rows.length ? (
                  <Text color="secondary">{t('queries.result.empty')}</Text>
                ) : single ? (
                  <section className={styles.answer}>
                    <Text color="secondary">
                      {labelOf(search.measure, search.test)} ·{' '}
                      {t(`queries.aggregates.${search.aggregate}`)}
                    </Text>
                    <span className={styles.value}>{formatMetric(single.value, unit)}</span>
                    <Stack wrap="wrap" gap={3}>
                      {search.aggregate !== 'median' && single.runs > 1 && (
                        <Text>
                          {t('queries.result.median')}: {formatMetric(single.median, unit)}
                        </Text>
                      )}
                      <Text>
                        {t('queries.result.runs')}: {single.runs}
                      </Text>
                      <Text>
                        {t('queries.result.lastRun')}: {formatDateTime(single.last_run_at)}
                      </Text>
                      <AppLink to="/t/$slug/runs/$id" params={{ slug, id: single.run_id }}>
                        {t(
                          search.aggregate === 'median'
                            ? 'queries.result.closest'
                            : 'queries.result.openRun'
                        )}
                      </AppLink>
                    </Stack>
                  </section>
                ) : (
                  <DataTable<ResultRow>
                    columns={resultColumns}
                    data={rows}
                    getRowId={(row) => `${row.run_id}:${Object.values(row.key).join('/')}`}
                    clientSort
                    aria-label={t('queries.result.title')}
                  />
                )}
              </Stack>
            </Stack>
          ) : (
            <Stack direction="column" gap={2}>
              <SectionTitle right={<TableSettings prefs={savedPrefs} />}>
                {t('queries.saved.title')}
              </SectionTitle>
              <DataTable<PackQuery>
                columns={savedPrefs.visible}
                data={savedList.data?.items ?? []}
                getRowId={(query) => query.id}
                density={savedPrefs.density}
                loading={savedList.isPending}
                error={savedList.error}
                onRetry={() => void savedList.refetch()}
                empty={{ message: t('queries.saved.empty') }}
                aria-label={t('queries.saved.title')}
              />
            </Stack>
          )}
        </Box>
      </PageFill>{' '}
      {saving && spec && (
        <SaveQueryModal
          slug={slug}
          spec={spec}
          current={saved.data}
          onClose={() => setSaving(false)}
          onSaved={(query) => {
            setSaving(false)
            void refresh()
            void navigate({ to: '/t/$slug/queries', params: { slug }, search: { id: query.id } })
          }}
        />
      )}
      {doomed && (
        <ConfirmModal
          isOpen
          title={t('queries.saved.deleteTitle', { name: doomed.name })}
          body={t('queries.saved.deleteBody')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate(doomed)}
          onDismiss={() => setDoomed(undefined)}
        />
      )}
    </Page>
  )
}

// A filter takes a dimension and the values it may take; the values are
// offered from what the measure's rows carry.
function FilterRow({
  filter,
  catalog,
  dimensions,
  onChange,
  onRemove,
}: {
  filter: Filter
  catalog: PackQueryCatalog | undefined
  dimensions: ReturnType<typeof dimensionOptions>
  onChange: (next: Filter) => void
  onRemove: () => void
}) {
  const { t } = useTranslation()
  return (
    <Stack alignItems="flex-end" wrap="wrap" gap={1}>
      <InlineField label={t('queries.form.filterDimension')}>
        <Combobox
          aria-label={t('queries.form.filterDimension')}
          value={filter.dimension || null}
          options={dimensions.map((dimension) => ({
            value: dimension.value,
            label: dimensionTitle(t, dimension.value),
          }))}
          onChange={(option) => {
            if (option?.value) onChange({ dimension: option.value, values: [] })
          }}
        />
      </InlineField>
      <InlineField label={t('queries.form.filterValues')}>
        <MultiCombobox
          aria-label={t('queries.form.filterValues')}
          value={filter.values}
          options={(catalog?.values[filter.dimension] ?? []).map((value) => ({
            value: value.value,
            label: `${value.value} (${value.rows})`,
          }))}
          placeholder={t('queries.form.anyValue')}
          onChange={(picked) =>
            onChange({ dimension: filter.dimension, values: picked.map((option) => option.value) })
          }
        />
      </InlineField>
      <IconButton
        name="times"
        tooltip={t('common.actions.remove')}
        aria-label={t('common.actions.remove')}
        onClick={onRemove}
      />
    </Stack>
  )
}
