import type { PackHardwareGroup, PackRatingEntry } from '@api/types'
import { CompareSelectionButton } from '@components/CompareSelectionButton'
import type { CellLink } from '@components/DataTable/cells'
import { col } from '@components/DataTable/columns'
import { DataTable, type DataTableColumn } from '@components/DataTable/DataTable'
import { Badge, Stack, Text } from '@grafana/ui'
import { formatMetric, shortId } from '@helpers/format'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

// One comparison table of a package rating: the rank it ranks by, the values
// every row of the table shares, then the places. Used by the tenant rating,
// the public leaderboard and its embed.
export function PackRatingTable({
  head,
  rows,
  texts,
  slug,
}: {
  head: PackRatingEntry
  rows: PackRatingEntry[]
  texts: ReadonlyMap<string, string> | undefined
  /** Tenant mode: rows open their run inside the tenant; public mode: the entry names its tenant. */
  slug?: string
}) {
  const { t } = useTranslation()
  const [selected, setSelected] = useState<Record<string, boolean>>({})
  const title = (key: string) => texts?.get(key) ?? key
  const shared = { ...head.labels, ...head.compare, ...head.partition }
  const columns = useMemo<DataTableColumn<PackRatingEntry>[]>(
    () => [
      col.custom<PackRatingEntry>({
        id: 'place',
        header: t('results.rating.columns.rank'),
        width: 75,
        align: 'right',
        value: (row) => row.rank,
        cell: (row) => row.rank,
      }),
      col.identity<PackRatingEntry>({
        id: 'entry',
        header: t('results.rating.columns.run'),
        minWidth: 170,
        render: (row) =>
          slug
            ? {
                title: row.pack,
                subtitle: shortId(row.run_id),
                link: { to: '/t/$slug/runs/$id', params: { slug, id: row.run_id } },
              }
            : {
                title: row.tenant_name ?? t('results.rating.anonymous'),
                subtitle: row.pack,
                // The public report of the run holding the value, when its author keeps it shared.
                link: reportLink(row.share_token),
              },
      }),
      col.custom<PackRatingEntry>({
        id: 'value',
        // The result column is named after the measure the rank compares.
        header: texts?.get(`measures.${head.measure}`) ?? t('results.packRating.value'),
        align: 'right',
        value: (row) => row.value,
        cell: (row) => formatMetric(row.value, row.unit),
      }),
      col.custom<PackRatingEntry>({
        id: 'origin',
        header: t('results.rating.columns.hardware'),
        value: (row) => row.origin,
        cell: (row) => (
          <Stack direction="column" gap={0}>
            {row.origin === 'brought' ? (
              <Badge color="orange" text={t('results.packRating.brought')} />
            ) : (
              row.class && <Text>{t('results.rating.class', { class: row.class })}</Text>
            )}
            {(row.machines ?? []).map((group) => (
              <Text key={machineKey(group)} variant="bodySmall" color="secondary">
                {t('results.rating.machine', {
                  count: group.count,
                  model: group.model || t('results.rating.unknownCpu'),
                  vcpu: group.vcpu,
                  ram: group.ram_gb,
                  platform: group.platform,
                })}
              </Text>
            ))}
            {row.origin !== 'brought' && !row.class && !row.machines?.length && '—'}
          </Stack>
        ),
      }),
      col.custom<PackRatingEntry>({
        id: 'count',
        header: t('results.rating.columns.runs'),
        align: 'right',
        value: (row) => row.runs,
        cell: (row) => row.runs,
      }),
    ],
    [texts, head.measure, slug, t]
  )
  return (
    <section>
      <Text element="h3" variant="h5">
        {title(`tests.${head.test}`)} · {title(`ranks.${head.key}`)}
      </Text>
      <Stack gap={1} wrap="wrap">
        <Badge color="blue" text={t(`results.packRating.aggregate.${head.aggregate}`)} />
        {Object.entries(shared).map(([key, value]) => (
          <Badge
            key={key}
            color="darkgrey"
            text={`${texts?.get(`inputs.${key}`) ?? key}: ${value}`}
          />
        ))}
      </Stack>
      <DataTable
        columns={columns}
        data={rows}
        getRowId={(row) => row.pack}
        selected={slug === undefined ? undefined : selected}
        onSelectedChange={slug === undefined ? undefined : setSelected}
        bulkActions={
          slug === undefined
            ? undefined
            : (versions) => (
                <CompareSelectionButton
                  slug={slug}
                  ids={rows.filter((row) => versions.includes(row.pack)).map((row) => row.run_id)}
                />
              )
        }
      />
    </section>
  )
}

// A group of equal machines is one line: its identity is its key.
function machineKey(group: PackHardwareGroup) {
  return [
    group.count,
    group.model,
    group.vcpu,
    group.ram_gb,
    group.platform,
    ...(group.disks ?? []),
  ].join('|')
}

// The public report a global row opens; none when the run is not shared.
function reportLink(token: string | undefined): CellLink | undefined {
  return token ? { to: '/s/$token', params: { token } } : undefined
}
