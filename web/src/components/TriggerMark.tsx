import type { Run } from '@api/types'
import type { IconName } from '@grafana/data'
import { Icon, Tooltip } from '@grafana/ui'
import { useTranslation } from 'react-i18next'

const icons: Record<Run['trigger'], IconName> = {
  manual: 'user',
  suite: 'layer-group',
  matrix: 'apps',
  api: 'brackets-curly',
  schedule: 'clock-nine',
}

export function TriggerMark({ trigger }: { trigger: Run['trigger'] }) {
  const { t } = useTranslation()
  const label = t(`common.trigger.${trigger}`)
  return (
    <Tooltip content={label}>
      <Icon name={icons[trigger]} aria-label={label} />
    </Tooltip>
  )
}
