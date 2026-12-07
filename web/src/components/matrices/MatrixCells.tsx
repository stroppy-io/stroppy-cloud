import { type MatrixCell, presetQueries } from '@api/queries/presets'
import type { Run } from '@api/types'
import { AppLink } from '@app/AppLink'
import { SimpleTable } from '@components/report/ReportPrimitives'
import { StatusBadge } from '@components/StatusBadge'
import { Badge, Stack } from '@grafana/ui'
import { inputSummary } from '@helpers/test-address'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { outcomeOf } from './matrix-model'

// The names of the presets cells refer to, by id.
export function usePresetNames(slug: string) {
  const presets = useQuery(presetQueries.list(slug, undefined))
  return new Map((presets.data?.items ?? []).map((preset) => [preset.id, preset.name]))
}

// How a run of a cell went, as far as the owner of the table has read it.
export type CellRun = Pick<Run, 'id' | 'status'>

// The cells of a matrix — a preview before the launch or a submission after
// it — one per combination of a preset and the values of the axes: what each
// would launch and whether it can, or did. With the runs of a submission
// each cell also shows how its run went.
export function MatrixCells({
  slug,
  cells,
  runs,
}: {
  slug: string
  cells: MatrixCell[]
  runs?: ReadonlyMap<string, CellRun>
}) {
  const { t, i18n } = useTranslation()
  const names = usePresetNames(slug)

  return (
    <SimpleTable>
      <thead>
        <tr>
          <th className="num">#</th>
          <th>{t('matrices.cell.preset')}</th>
          <th>{t('matrices.cell.inputs')}</th>
          <th>{t('matrices.cell.test')}</th>
          <th>{t('matrices.cell.result')}</th>
        </tr>
      </thead>
      <tbody>
        {cells.map((cell) => {
          const outcome = outcomeOf(cell)
          const made = outcome.kind === 'ready' && outcome.run ? runs?.get(outcome.run) : undefined
          return (
            <tr key={cell.index}>
              <td className="num">{cell.index + 1}</td>
              <td>{names.get(cell.preset_id) ?? cell.preset_id}</td>
              <td>{inputSummary(cell.inputs, 6) || '—'}</td>
              <td className="mono">{cell.test ?? '—'}</td>
              <td>
                {outcome.kind === 'refused' ? (
                  <Badge color="red" text={reasonText(outcome.reason, i18n.exists, i18n.t)} />
                ) : outcome.run ? (
                  <Stack gap={1.5} alignItems="center">
                    {made && <StatusBadge status={made.status} />}
                    <AppLink to="/t/$slug/runs/$id" params={{ slug, id: outcome.run }}>
                      {t('matrices.cell.launched')}
                    </AppLink>
                  </Stack>
                ) : (
                  <Badge color="green" text={t('matrices.cell.ready')} />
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
