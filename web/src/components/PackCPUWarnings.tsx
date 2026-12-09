import type { Schemas } from '@api/types'
import { Alert } from '@grafana/ui'
import { useTranslation } from 'react-i18next'

export function PackCPUWarnings({
  warnings,
}: {
  warnings?: readonly Schemas['PackCPUShortfall'][]
}) {
  const { t } = useTranslation()
  return warnings?.map(({ role, machine, actual_vcpu, nominal_vcpu }) => (
    <Alert
      key={`${role}:${machine}`}
      severity="warning"
      title={t('common.packCPUShortfall', { role, machine, actual_vcpu, nominal_vcpu })}
      bottomSpacing={0}
    />
  ))
}
