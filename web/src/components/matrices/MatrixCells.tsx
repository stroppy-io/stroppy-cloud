import { packQueries } from '@api/queries/packs'
import { type MatrixCell, type MatrixCellComparison, presetQueries } from '@api/queries/presets'
import type { Run } from '@api/types'
import { AppLink } from '@app/AppLink'
import { PackCPUWarnings } from '@components/PackCPUWarnings'
import { PackRunCell } from '@components/pack-pages/PackRunCell'
import { testTexts } from '@components/packs/pack-launch'
import { SimpleTable } from '@components/report/ReportPrimitives'
import { StatusBadge } from '@components/StatusBadge'
import { Badge, Stack, Text } from '@grafana/ui'
import { formatDuration } from '@helpers/format'
import { noPackRows, type PackRows, packRowKeys, packRowTitle } from '@helpers/pack-rows'
import { refusalWords } from '@helpers/pack-texts'
import { stageText } from '@helpers/run-progress'
import {
  inputSummary,
  onMajorLine,
  parseTestAddress,
  type TestAddress,
} from '@helpers/test-address'
import { useNow } from '@hooks/useNow'
import { useQueries, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { outcomeOf } from './matrix-model'

// The names of the presets cells refer to, by id.
export function usePresetNames(slug: string) {
  const presets = useQuery(presetQueries.list(slug, undefined))
  return new Map((presets.data?.items ?? []).map((preset) => [preset.id, preset.name]))
}

// The words of the tests whose refused cells declare refusals, by the test address a
// cell pins: a refusal is said in its package's words.
export function useRefusalWords(slug: string, cells: readonly MatrixCell[]) {
  const { i18n } = useTranslation()
  const pinned: [test: string, at: TestAddress][] = []
  for (const cell of cells) {
    const at = cell.test ? parseTestAddress(cell.test) : undefined
    if (
      at &&
      cell.test &&
      !onMajorLine(at) &&
      cell.refusals?.length &&
      !pinned.some(([test]) => test === cell.test)
    ) {
      pinned.push([cell.test, at])
    }
  }
  const words = useQueries({
    queries: pinned.map(([, at]) =>
      packQueries.texts(slug, at.owner, at.name, at.line, i18n.language)
    ),
  })
  return new Map<string, ReadonlyMap<string, string> | undefined>(
    pinned.map(([test, at], i) => {
      const data = words[i]?.data
      return [test, data ? testTexts(data, at.key) : undefined]
    })
  )
}

// How a run of a cell went, as far as the owner of the table has read it.
export type CellRun = Pick<Run, 'id' | 'status' | 'summary' | 'pack'>

// The cells of a matrix — a preview before the launch or a submission after
// it — one per combination of a preset and the values of the axes: what each
// would launch and whether it can, or did. With the runs of a submission
// each cell also shows how its run went.
export function MatrixCells({
  slug,
  cells,
  runs,
  packRows = noPackRows,
  comparisons,
}: {
  slug: string
  cells: MatrixCell[]
  runs?: ReadonlyMap<string, CellRun>
  packRows?: PackRows
  comparisons?: ReadonlyMap<number, MatrixCellComparison>
}) {
  const { t, i18n } = useTranslation()
  const names = usePresetNames(slug)
  const words = useRefusalWords(slug, cells)
  const columns = packRowKeys(packRows)
  const hasEstimates = cells.some((cell) => cell.expected_ms !== undefined)
  const now = useNow(
    1000,
    [...(runs?.values() ?? [])].some((run) => !!run.summary?.pack_step)
  )

  return (
    <SimpleTable>
      <thead>
        <tr>
          <th className="num">#</th>
          <th>{t('matrices.cell.preset')}</th>
          <th>{t('matrices.cell.inputs')}</th>
          <th>{t('matrices.cell.test')}</th>
          {hasEstimates && <th className="num">{t('matrices.cell.expected')}</th>}
          {columns.map((column) => (
            <th key={column} scope="col">
              {packRowTitle(packRows, column)}
            </th>
          ))}
          <th>{t('common.fields.status')}</th>
        </tr>
      </thead>
      <tbody>
        {cells.map((cell) => {
          const outcome = outcomeOf(cell)
          const made = outcome.kind === 'ready' && outcome.run ? runs?.get(outcome.run) : undefined
          const progress = made && stageText(made, t, now)
          const comparison = comparisons?.get(cell.index)
          return (
            <tr key={cell.index}>
              <td className="num">{cell.index + 1}</td>
              <td>{names.get(cell.preset_id) ?? cell.preset_id}</td>
              <td>{inputSummary(cell.inputs, 6) || '—'}</td>
              <td className="mono">{cell.test ?? '—'}</td>
              {hasEstimates && (
                <td className="num">
                  {cell.expected_ms === undefined ? '—' : formatDuration(cell.expected_ms / 1000)}
                </td>
              )}
              {columns.map((column) => (
                <td key={column}>
                  {made ? (
                    <PackRunCell run={made} rows={packRows} column={column} slug={slug} />
                  ) : (
                    '—'
                  )}
                </td>
              ))}
              <td>
                {outcome.kind === 'refused' ? (
                  <Stack direction="column" gap={0.5}>
                    <Badge color="red" text={reasonText(outcome.reason, i18n.exists, i18n.t)} />
                    {refusalWords(cell.refusals, cell.test ? words.get(cell.test) : undefined).map(
                      (word) => (
                        <Text key={word} variant="bodySmall" color="secondary">
                          {word}
                        </Text>
                      )
                    )}
                  </Stack>
                ) : outcome.run ? (
                  <Stack gap={1.5} alignItems="center">
                    {made && <StatusBadge status={made.status} />}
                    <AppLink to="/t/$slug/runs/$id" params={{ slug, id: outcome.run }}>
                      {t('matrices.cell.launched')}
                    </AppLink>
                    {progress && <Text color="secondary">{progress}</Text>}
                    {comparison && (
                      <AppLink
                        to="/t/$slug/compare"
                        params={{ slug }}
                        search={{ runs: [comparison.previous_run_id, comparison.run_id] }}
                      >
                        {t('matrices.run.cellVerdict', comparison)}
                      </AppLink>
                    )}
                  </Stack>
                ) : (
                  <Stack direction="column" gap={1} alignItems="flex-start">
                    <Badge color="green" text={t('matrices.cell.ready')} />
                    <PackCPUWarnings warnings={cell.warnings} />
                  </Stack>
                )}
              </td>
            </tr>
          )
        })}
      </tbody>
    </SimpleTable>
  )
}

// A refusal is a machine code: the console's words for it when it has them,
// the code itself otherwise.
function reasonText(reason: string, has: (key: string) => boolean, get: (key: string) => string) {
  const key = `common.errors.reasons.${reason}`
  return has(key) ? get(key) : reason
}
