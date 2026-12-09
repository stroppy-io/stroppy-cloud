import { keys } from '@api/queries/keys'
import {
  type PackQuery,
  type PackQueryCatalog,
  tenantQueryMutations,
  tenantQueryQueries,
} from '@api/queries/tenant-queries'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { Dash } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { useTablePrefs } from '@components/DataTable/prefs'
import { TableSettings } from '@components/DataTable/TableSettings'
import {
  Button,
  Combobox,
  ConfirmModal,
  EmptyState,
  Field,
  IconButton,
  InlineField,
  LoadingPlaceholder,
  MultiCombobox,
  RadioButtonGroup,
  Select,
  Stack,
  Text,
} from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { formatDateTime } from '@helpers/time'
import { useTenant } from '@hooks/useTenant'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import type { TFunction } from 'i18next'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  AGGREGATES,
  dimensionOptions,
  type Filter,
  filtersOf,
  maxFilters,
  measureKey,
  measureOptions,
  type QuerySearch,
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
const measureLabel = (measure: string, test: string | undefined) =>
  test ? `${measure} · ${test}` : measure

// The title of a dimension: the platform's facts have words, a label or an
// input is named by its kind and its key.
export function dimensionTitle(t: TFunction, dimension: string): string {
  const [kind, key] = dimension.split('.')
  if (key) return `${t(`queries.dimensionKinds.${kind}`)}: ${key}`
  return t(`queries.dimensions.${dimension}`)
}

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
    enabled: !!search.measure,
  })
  const answer = useQuery({
    ...tenantQueryQueries.execute(slug, spec),
    enabled: !!spec,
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

  const options = measureOptions(measures.data?.data ?? [])
  const dimensions = dimensionOptions(catalog.data)
  const unit = answer.data?.unit
  const resultColumns = useMemo<DataTableColumn<ResultRow>[]>(
    () => [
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
        header: t('queries.result.value'),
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
            {t('queries.result.openRun')}
          </AppLink>
        ),
      }),
    ],
    [answer.data?.columns, unit, t, slug]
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
        value: (query) => measureLabel(query.spec.measure, query.spec.test),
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
    [t, slug, writable]
  )
  const savedPrefs = useTablePrefs('query-saved', savedColumns)

  const used = new Set(filters.map((filter) => filter.dimension))
  const spare = dimensions.filter((dimension) => !used.has(dimension.value))
  const nextDimension = spare.find(({ value }) => value === 'provider') ?? spare[0]
  const rows = answer.data?.rows ?? []

  return (
    <Page width="wide">
      <PageHeader
        icon="chart-line"
        title={t('queries.title')}
        subtitle={t('queries.subtitle')}
        actions={
          writable && (
            <Button icon="save" disabled={!spec} onClick={() => setSaving(true)}>
              {t('queries.save')}
            </Button>
          )
        }
      />
      <Stack direction="column" gap={4}>
        <Stack direction="column" gap={2}>
          <SectionTitle>{t('queries.form.title')}</SectionTitle>
          <Field label={t('queries.form.measure')} description={t('queries.form.measureHint')}>
            <Combobox
              aria-label={t('queries.form.measure')}
              isClearable
              value={
                search.measure
                  ? measureKey({ measure: search.measure, test: search.test ?? '' })
                  : null
              }
              options={options}
              loading={measures.isPending}
              onChange={(option) => {
                // Another measure has other columns and filters.
                const picked = options.find((candidate) => candidate.value === option?.value)
                onSearchChange({
                  measure: picked?.measure.measure,
                  test: picked?.measure.test,
                  rows: [],
                  filter: [],
                })
              }}
            />
          </Field>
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
              options={WINDOWS.map((value) => ({ value, label: t(`queries.windows.${value}`) }))}
              value={search.window}
              onChange={(option) => {
                if (option?.value) onSearchChange({ window: option.value })
              }}
            />
          </InlineField>
          <Field label={t('queries.form.columns')} description={t('queries.form.columnsHint')}>
            <MultiCombobox
              aria-label={t('queries.form.columns')}
              value={search.rows}
              options={dimensions.map((dimension) => ({
                value: dimension.value,
                label: dimensionTitle(t, dimension.value),
                description: t(`queries.dimensionKinds.${dimension.group}`),
              }))}
              loading={catalog.isPending}
              onChange={(picked) => onSearchChange({ rows: picked.map((option) => option.value) })}
            />
          </Field>
          <Stack direction="column" gap={1}>
            <Text weight="medium">{t('queries.form.filters')}</Text>
            {filters.map((filter) => (
              <FilterRow
                key={filter.dimension}
                filter={filter}
                catalog={catalog.data}
                dimensions={dimensions.filter(
                  ({ value }) => value === filter.dimension || !used.has(value)
                )}
                onChange={(next) => onSearchChange(withFilter(search, next, filter.dimension))}
                onRemove={() => onSearchChange(withoutFilter(search, filter.dimension))}
              />
            ))}
            <div>
              <Button
                size="sm"
                variant="secondary"
                icon="plus"
                disabled={!search.measure || !nextDimension || filters.length >= maxFilters}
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
        </Stack>

        <Stack direction="column" gap={2}>
          <SectionTitle>{t('queries.result.title')}</SectionTitle>
          {!search.measure ? (
            <EmptyState variant="call-to-action" message={t('queries.form.pickMeasure')} />
          ) : answer.isPending ? (
            <LoadingPlaceholder text={t('common.misc.loading')} />
          ) : answer.isError ? (
            <ErrorState error={answer.error} onRetry={() => void answer.refetch()} compact />
          ) : !rows.length ? (
            <EmptyState variant="completed" message={t('queries.result.empty')} />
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
      </Stack>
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
