import type { Schemas } from '@api/types'
import { statValue } from '@components/metrics/stat-value'
import { css, cx } from '@emotion/css'
import { formattedValueToString, type GrafanaTheme2 } from '@grafana/data'
import { Badge, Text, useStyles2, useTheme2 } from '@grafana/ui'
import { formatComparisonDelta } from '@helpers/comparison'
import { useTranslation } from 'react-i18next'
import { compareChecks, compareStat, type PackCompare } from './compare-model'
import { numericSeries, widgetFrames } from './widget-frames'

const getStyles = (theme: GrafanaTheme2) => ({
  table: css({
    borderCollapse: 'collapse',
    fontSize: theme.typography.bodySmall.fontSize,
    'th, td': {
      padding: theme.spacing(0.5, 1),
      borderBottom: `1px solid ${theme.colors.border.weak}`,
      textAlign: 'right',
      whiteSpace: 'nowrap',
    },
    'th:first-child, td:first-child': { textAlign: 'left' },
    th: { color: theme.colors.text.secondary, fontWeight: theme.typography.fontWeightMedium },
  }),
  measure: css({ fontWeight: theme.typography.fontWeightMedium }),
  value: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontVariantNumeric: 'tabular-nums',
  }),
  diff: css({ marginLeft: theme.spacing(1) }),
  better: css({ color: theme.colors.success.text }),
  worse: css({ color: theme.colors.error.text }),
  same: css({ color: theme.colors.text.secondary }),
})

const outcome: Record<
  'better' | 'worse' | 'same',
  (styles: ReturnType<typeof getStyles>) => string
> = {
  better: (styles) => styles.better,
  worse: (styles) => styles.worse,
  same: (styles) => styles.same,
}

// A stat over the compared runs: a measure per row, a value per run, and
// beside every value but the baseline's how it differs from the baseline.
export function PackCompareStat({
  widget,
  compare,
  texts,
}: {
  widget: Schemas['PackWidget']
  compare: PackCompare
  texts: ReadonlyMap<string, string>
}) {
  const { t } = useTranslation()
  const theme = useTheme2()
  const styles = useStyles2(getStyles)
  const measure = widget.sources?.find((source) => source.kind === 'measure_value')?.measure
  const seriesOf = (run: PackCompare['runs'][number]) =>
    numericSeries(widgetFrames(widget, run.batch), texts)
  const series = compare.runs.map((run) => [run.id, seriesOf(run)] as const)
  const rows = compareStat(
    (run) => seriesOf(run),
    compare,
    measure === undefined ? undefined : compare.higherIsBetter(measure)
  )
  // The field behind each value: it carries the measure's unit.
  const fieldOf = new Map(
    series.flatMap(([id, list]) => list.map((one) => [`${id}\n${one.label}`, one.field] as const))
  )

  if (!rows.length) return <Text color="secondary">{t('runs.metrics.noData')}</Text>

  return (
    <table className={styles.table}>
      <thead>
        <tr>
          <th>{t('runs.compare.metric')}</th>
          {compare.runs.map((run) => (
            <th key={run.id}>{run.label}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={row.label}>
            <td className={styles.measure}>{row.label}</td>
            {compare.runs.map((run) => {
              const cell = row.cells.get(run.id)
              const field = fieldOf.get(`${run.id}\n${row.label}`)
              if (!cell || !field) {
                return <td key={run.id}>—</td>
              }
              return (
                <td key={run.id}>
                  <span className={styles.value}>
                    {formattedValueToString(statValue(field, theme))}
                  </span>
                  {cell.diff && (
                    <span className={cx(styles.diff, outcome[cell.diff.verdict](styles))}>
                      {formatComparisonDelta(cell.diff.pct)}
                    </span>
                  )}
                </td>
              )
            })}
          </tr>
        ))}
      </tbody>
    </table>
  )
}

// The checks of a widget over the compared runs: what each run made of each.
export function PackCompareChecks({ compare, path }: { compare: PackCompare; path: string }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const rows = compareChecks(compare, path, (at) => t('packs.pages.checkNumber', { n: at + 1 }))
  if (!rows.length) return <Text color="secondary">{t('runs.metrics.noData')}</Text>

  return (
    <table className={styles.table}>
      <thead>
        <tr>
          <th>{t('packs.pages.checksTitle')}</th>
          {compare.runs.map((run) => (
            <th key={run.id}>{run.label}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((row) => (
          <tr key={row.label}>
            <td className={styles.measure}>{row.label}</td>
            {compare.runs.map((run) => {
              const ok = row.cells.get(run.id)
              return (
                <td key={run.id}>
                  {ok === undefined && !row.cells.has(run.id) ? (
                    '—'
                  ) : (
                    <Badge
                      color={ok === undefined ? 'blue' : ok ? 'green' : 'red'}
                      text={t(
                        `packs.pages.checkStatus.${ok === undefined ? 'undetermined' : ok ? 'passed' : 'failed'}`
                      )}
                    />
                  )}
                </td>
              )
            })}
          </tr>
        ))}
      </tbody>
    </table>
  )
}
