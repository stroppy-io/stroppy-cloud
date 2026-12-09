import type { Schemas } from '@api/types'
import { ReportSection, SimpleTable } from '@components/report/ReportPrimitives'
import { StatusBadge } from '@components/StatusBadge'
import { Badge, Stack, Text } from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { useTranslation } from 'react-i18next'

// A public snapshot has no launch inputs, credentials or links into the tenant.
export function MatrixReport({
  matrix,
  title,
}: {
  matrix: Schemas['SharedMatrixRun']
  title?: string
}) {
  const { t } = useTranslation()
  return (
    <ReportSection id="matrix" index={1} title={title ?? matrix.name}>
      <SimpleTable>
        <thead>
          <tr>
            <th className="num">#</th>
            <th>{t('matrices.cell.preset')}</th>
            <th>{t('matrices.cell.test')}</th>
            <th>{t('matrices.cell.result')}</th>
          </tr>
        </thead>
        <tbody>
          {matrix.cells.map((cell) => (
            <tr key={cell.index}>
              <td className="num">{cell.index + 1}</td>
              <td>{cell.name}</td>
              <td className="mono">{cell.test}</td>
              <td>
                <Stack direction="column" gap={0.5}>
                  {cell.status && <StatusBadge status={cell.status} />}
                  {cell.refusal && (
                    <Badge
                      color="red"
                      text={t(`common.errors.reasons.${cell.refusal}`, {
                        defaultValue: cell.refusal,
                      })}
                    />
                  )}
                  {cell.measures?.map((measure) => (
                    <Text key={measure.key}>
                      {measure.key}: {formatMetric(measure.value, measure.unit)}
                    </Text>
                  ))}
                  {!cell.status && !cell.refusal && '—'}
                </Stack>
              </td>
            </tr>
          ))}
        </tbody>
      </SimpleTable>
    </ReportSection>
  )
}
