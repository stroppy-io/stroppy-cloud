import { runMutations, runQueries } from '@api/queries/runs'
import type { Comparison, Run, Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { Combobox } from '@components/Combobox'
import { SpecChangesTable } from '@components/diff/SpecChangesTable'
import { compareLabels } from '@components/pack-pages/compare-model'
import { PackRunCell } from '@components/pack-pages/PackRunCell'
import { RelativeTime } from '@components/RelativeTime'
import { ShareModal } from '@components/ShareModal'
import { ContentSkeleton } from '@components/Skeleton'
import { StatusBadge } from '@components/StatusBadge'
import { css, cx } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Badge,
  Button,
  Checkbox,
  CollapsableSection,
  EmptyState,
  Icon,
  IconButton,
  Input,
  Stack,
  Text,
  Tooltip,
  useStyles2,
} from '@grafana/ui'
import {
  comparisonRequest,
  DEFAULT_COMPARISON_DEADBAND,
  formatComparisonDelta,
} from '@helpers/comparison'
import { formatDuration, formatMetric } from '@helpers/format'
import { packRunColumnKeys, packText } from '@helpers/pack-rows'
import { usePackRows } from '@hooks/usePackRows'
import { useRunTitle } from '@hooks/useRunTitle'
import { useTenant } from '@hooks/useTenant'
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ComparePackPages } from './ComparePackPages'
import { type CompareSearch, changedMetric } from './compare-search'

const getStyles = (theme: GrafanaTheme2) => ({
  picker: css({
    display: 'flex',
    alignItems: 'center',
    gap: theme.spacing(1),
    flexWrap: 'wrap',
    marginBottom: theme.spacing(2),
  }),
  chips: css({ display: 'flex', gap: theme.spacing(0.5), flexWrap: 'wrap', alignItems: 'center' }),
  chip: css({
    display: 'inline-flex',
    alignItems: 'center',
    gap: theme.spacing(0.5),
    border: `1px solid ${theme.colors.border.medium}`,
    borderRadius: theme.shape.radius.pill,
    padding: theme.spacing(0, 0.5, 0, 1),
    fontSize: theme.typography.bodySmall.fontSize,
    background: theme.colors.background.secondary,
    maxWidth: 260,
  }),
  chipBase: css({
    borderColor: theme.colors.primary.border,
    background: theme.colors.primary.transparent,
  }),
  wrap: css({
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    overflow: 'auto',
  }),
  table: css({
    width: '100%',
    borderCollapse: 'separate',
    borderSpacing: 0,
    fontSize: theme.typography.body.fontSize,
    'th, td': {
      padding: theme.spacing(1, 1.5),
      borderBottom: `1px solid ${theme.colors.border.weak}`,
      textAlign: 'right',
      whiteSpace: 'nowrap',
    },
    'th:first-child, td:first-child': {
      textAlign: 'left',
      position: 'sticky',
      left: 0,
      background: theme.colors.background.primary,
      zIndex: 1,
    },
    th: {
      background: theme.colors.background.secondary,
      color: theme.colors.text.secondary,
      fontWeight: theme.typography.fontWeightMedium,
      verticalAlign: 'top',
      position: 'sticky',
      top: 0,
      zIndex: 2,
    },
    'th:first-child': { zIndex: 3 },
  }),
  colHead: css({
    display: 'flex',
    flexDirection: 'column',
    alignItems: 'flex-end',
    gap: 2,
    minWidth: 180,
    textAlign: 'right',
    whiteSpace: 'normal',
  }),
  metric: css({ fontWeight: theme.typography.fontWeightMedium }),
  unit: css({ color: theme.colors.text.secondary, fontSize: theme.typography.bodySmall.fontSize }),
  value: css({
    fontVariantNumeric: 'tabular-nums',
    fontFamily: theme.typography.fontFamilyMonospace,
  }),
  diff: css({ fontSize: theme.typography.bodySmall.fontSize, marginLeft: theme.spacing(0.75) }),
  better: css({ color: theme.colors.success.text }),
  worse: css({ color: theme.colors.error.text }),
  same: css({ color: theme.colors.text.secondary }),
  missing: css({ color: theme.colors.text.disabled }),
  verdicts: css({
    display: 'flex',
    gap: theme.spacing(1),
    fontSize: theme.typography.bodySmall.fontSize,
  }),
  deadband: css({ display: 'inline-flex', alignItems: 'center', gap: theme.spacing(0.5) }),
})

// runOf is the run a comparison column shows: enough of it for its package
// cells.
function runOf(
  column: Comparison['columns'][number]
): Pick<Run, 'id' | 'pack'> & Partial<Pick<Run, 'status'>> {
  return { id: column.run_id, pack: column.pack, status: column.status }
}

function RunPicker({
  slug,
  exclude,
  onPick,
}: {
  slug: string
  exclude: string[]
  onPick: (id: string) => void
}) {
  const { t } = useTranslation()
  const runTitle = useRunTitle()
  const list = useInfiniteQuery({
    ...runQueries.list(slug, {
      status: ['completed', 'failed'],
      sort: 'started_at',
      order: 'desc',
      limit: 50,
    }),
    placeholderData: keepPreviousData,
  })
  const options = (list.data?.pages[0]?.data ?? [])
    .filter((r: Run) => !!r.pack && !exclude.includes(r.id))
    .map((r: Run) => ({
      label: runTitle(r),
      value: r.id,
      description: r.pack?.test,
    }))
  return (
    <Combobox
      width={40}
      placeholder={t('runs.compare.addRun')}
      options={options}
      value={null}
      loading={list.isFetching}
      onChange={(o) => o && onPick(o.value)}
    />
  )
}

function CompareShare({
  slug,
  request,
  enabled,
}: {
  slug: string
  request: Schemas['CompareRequest']
  enabled: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        variant="secondary"
        icon="share-alt"
        disabled={!enabled}
        onClick={() => setOpen(true)}
      >
        {t('common.actions.share')}
      </Button>
      {enabled && open && (
        <ShareModal
          isOpen
          onClose={() => setOpen(false)}
          defaultTitle={t('runs.compare.shareTitle', { count: request.run_ids.length })}
          onCreate={(input) =>
            runMutations.shareComparison(slug, {
              ...request,
              ...input,
              title: input.title || undefined,
            })
          }
        />
      )}
    </>
  )
}

export function ComparePage({
  search,
  onSearchChange,
}: {
  search: CompareSearch
  onSearchChange: (next: Partial<CompareSearch>) => void
}) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug, can } = useTenant()
  const ids = search.runs
  const runTitle = useRunTitle()
  const body = comparisonRequest(ids, search.baseline, search.deadband)
  const cmp = useQuery(runQueries.compare(slug, body))
  const data = cmp.isSuccess && !cmp.isPlaceholderData ? cmp.data : undefined
  const metrics = data?.metrics.filter((row) => !search.changes || changedMetric(row.cells)) ?? []
  const labels = compareLabels(
    (data?.columns ?? []).map((column) => ({
      run_id: column.run_id,
      name: runTitle({ id: column.run_id, pack: column.pack }),
    }))
  )
  const baseline = data?.baseline_run_id ?? body.baseline_run_id
  // A package run's stand and load come from its pinned test's row, as in
  // the run table, and a measure is titled with its package's own words.
  const runs = useMemo(() => data?.columns.map(runOf) ?? [], [data])
  const pack = usePackRows({ slug }, runs, false)
  // The test the baseline's render names: a measure is titled as its
  // package words it.
  const baseTest = baseline && pack.runs.get(baseline)?.test
  const titleOf = (row: Comparison['metrics'][number]) =>
    packText(pack, baseTest, `measures.${row.key}`) ?? row.title ?? row.key
  const remove = (id: string) =>
    onSearchChange({
      runs: ids.filter((x) => x !== id),
      baseline: search.baseline === id ? undefined : search.baseline,
    })

  return (
    <Page width="wide">
      <PageHeader
        title={t('runs.compare.title')}
        icon="columns"
        breadcrumbs={[
          { label: t('runs.title'), to: '/t/$slug/runs', params: { slug } },
          { label: t('runs.compare.title') },
        ]}
        subtitle={t('runs.compare.subtitle')}
        actions={
          ids.length >= 2 && (
            <>
              <Checkbox
                label={t('runs.compare.changesOnly')}
                value={!!search.changes}
                onChange={(e) => onSearchChange({ changes: e.currentTarget.checked || undefined })}
              />
              <span className={styles.deadband}>
                <Tooltip content={t('runs.compare.deadbandHint')}>
                  <Text color="secondary" variant="bodySmall">
                    {t('runs.compare.deadband')}
                  </Text>
                </Tooltip>
                <Input
                  type="number"
                  width={8}
                  min={0}
                  max={50}
                  step="any"
                  suffix="%"
                  aria-label={t('runs.compare.deadband')}
                  value={body.deadband_pct}
                  onChange={(e) => {
                    const n = e.currentTarget.valueAsNumber
                    onSearchChange({
                      deadband:
                        !Number.isFinite(n) || n === DEFAULT_COMPARISON_DEADBAND ? undefined : n,
                    })
                  }}
                />
              </span>
              <CompareShare
                key={JSON.stringify([slug, body])}
                slug={slug}
                request={body}
                enabled={!!data && can('share')}
              />
            </>
          )
        }
      />
      <div className={styles.picker}>
        {ids.length > 0 && (
          <div className={styles.chips}>
            {ids.map((id) => {
              const col = data?.columns.find((c) => c.run_id === id)
              const isBase = id === baseline
              return (
                <span key={id} className={cx(styles.chip, isBase && styles.chipBase)}>
                  {col?.status && <StatusBadge status={col.status} iconOnly />}
                  <AppLink to="/t/$slug/runs/$id" params={{ slug, id }} plain>
                    <Text truncate>{labels.get(id) ?? id}</Text>
                  </AppLink>
                  {isBase ? (
                    <Badge text={t('runs.compare.baseline')} color="blue" />
                  ) : (
                    <IconButton
                      name="bookmark"
                      size="sm"
                      tooltip={t('runs.compare.setBaseline')}
                      onClick={() => onSearchChange({ baseline: id })}
                    />
                  )}
                  <IconButton
                    name="times"
                    size="sm"
                    tooltip={t('common.actions.remove')}
                    onClick={() => remove(id)}
                  />
                </span>
              )
            })}
          </div>
        )}
        {ids.length < 16 && (
          <RunPicker
            // A picked run leaves the field: a new field takes the next pick.
            key={ids.length}
            slug={slug}
            exclude={ids}
            onPick={(id) => onSearchChange({ runs: [...ids, id] })}
          />
        )}
        <Text color="secondary" variant="bodySmall">
          {t('runs.compare.count', { count: ids.length })}
        </Text>
      </div>

      {ids.length < 2 ? (
        <EmptyState
          variant="call-to-action"
          image={<Icon name="columns" size="xxxl" />}
          message={t('runs.compare.pickTitle')}
        >
          {t('runs.compare.pickHint')}
        </EmptyState>
      ) : cmp.isPending ? (
        <ContentSkeleton />
      ) : cmp.isError ? (
        <ErrorState error={cmp.error} onRetry={() => void cmp.refetch()} />
      ) : data ? (
        <Stack direction="column" gap={3}>
          <div className={styles.wrap}>
            <table className={styles.table}>
              <thead>
                <tr>
                  <th>{t('runs.compare.metric')}</th>
                  {data.columns.map((c) => {
                    const isBase = c.run_id === baseline
                    return (
                      <th key={c.run_id}>
                        <div className={styles.colHead}>
                          <Stack gap={0.5} alignItems="center">
                            {c.status && <StatusBadge status={c.status} iconOnly />}
                            <AppLink to="/t/$slug/runs/$id" params={{ slug, id: c.run_id }}>
                              {labels.get(c.run_id) ?? c.run_id}
                            </AppLink>
                            {isBase && <Badge text={t('runs.compare.baseline')} color="blue" />}
                          </Stack>
                          {c.pack && (
                            <Stack direction="column" gap={0.5}>
                              {packRunColumnKeys(pack, c.run_id).map((column) => (
                                <PackRunCell
                                  key={column}
                                  run={runOf(c)}
                                  rows={pack}
                                  column={column}
                                  slug={slug}
                                />
                              ))}
                            </Stack>
                          )}
                          <Text color="secondary" variant="bodySmall">
                            {c.summary?.provider_profile?.name ?? '—'}
                          </Text>
                          <Text color="secondary" variant="bodySmall">
                            <RelativeTime value={c.started_at} /> · {formatDuration(c.duration)}
                          </Text>
                          {!isBase && c.verdict && (
                            <span className={styles.verdicts} title={t('runs.compare.verdicts')}>
                              <span className={styles.better}>
                                <Icon name="arrow-up" size="sm" /> {c.verdict.better ?? 0}
                              </span>
                              <span className={styles.worse}>
                                <Icon name="arrow-down" size="sm" /> {c.verdict.worse ?? 0}
                              </span>
                              <span className={styles.same}>= {c.verdict.same ?? 0}</span>
                              {c.verdict.missing ? (
                                <span className={styles.missing}>? {c.verdict.missing}</span>
                              ) : null}
                            </span>
                          )}
                        </div>
                      </th>
                    )
                  })}
                </tr>
              </thead>
              <tbody>
                {metrics.map((row) => (
                  <tr key={row.key}>
                    <td>
                      <span className={styles.metric}>{titleOf(row)}</span>{' '}
                      <span className={styles.unit}>
                        {row.higher_is_better !== undefined && (
                          <Tooltip
                            content={
                              row.higher_is_better
                                ? t('runs.compare.higherBetter')
                                : t('runs.compare.lowerBetter')
                            }
                          >
                            <Icon
                              name={row.higher_is_better ? 'arrow-up' : 'arrow-down'}
                              size="xs"
                            />
                          </Tooltip>
                        )}
                      </span>
                    </td>
                    {data.columns.map((c) => {
                      const cell = row.cells.find((x) => x.run_id === c.run_id)
                      if (!cell?.present)
                        return (
                          <td key={c.run_id} className={styles.missing}>
                            —
                          </td>
                        )
                      const v = cell.verdict
                      return (
                        <td key={c.run_id}>
                          <span className={styles.value}>{formatMetric(cell.value, row.unit)}</span>
                          {v && v !== 'baseline' && cell.diff_pct !== undefined && (
                            <span
                              className={cx(
                                styles.diff,
                                v === 'better' && styles.better,
                                v === 'worse' && styles.worse,
                                v === 'same' && styles.same
                              )}
                            >
                              {formatComparisonDelta(cell.diff_pct)}
                            </span>
                          )}
                        </td>
                      )
                    })}
                  </tr>
                ))}
                {metrics.length === 0 && (
                  <tr>
                    <td colSpan={data.columns.length + 1} style={{ textAlign: 'center' }}>
                      <Text color="secondary">
                        {t(
                          data.metrics.length ? 'runs.compare.noChanges' : 'runs.compare.noMetrics'
                        )}
                      </Text>
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>

          <Stack direction="column" gap={1}>
            <SectionTitle>{t('runs.compare.specDiff')}</SectionTitle>
            {Object.entries(data.spec_diff).length === 0 ? (
              <Text color="secondary">{t('runs.compare.noSpecDiff')}</Text>
            ) : (
              Object.entries(data.spec_diff).map(([runId, diff]) => {
                return (
                  <CollapsableSection
                    key={runId}
                    isOpen
                    label={`${labels.get(runId) ?? runId} — ${t('runs.compare.changes', { count: diff.changes.length })}`}
                  >
                    <SpecChangesTable
                      changes={diff.changes}
                      aLabel={labels.get(baseline ?? '') ?? t('runs.compare.baseline')}
                      bLabel={labels.get(runId) ?? runId}
                    />
                  </CollapsableSection>
                )
              })
            )}
          </Stack>
          <ComparePackPages
            slug={slug}
            columns={data.columns}
            baseline={baseline ?? ''}
            metrics={data.metrics}
            deadbandPct={body.deadband_pct}
          />
        </Stack>
      ) : null}
    </Page>
  )
}
