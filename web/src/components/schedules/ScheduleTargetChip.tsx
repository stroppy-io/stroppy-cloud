import type { Schedule } from '@api/types'
import { AppLink } from '@app/AppLink'
import { Badge, Stack } from '@grafana/ui'
import { useTenant } from '@hooks/useTenant'
import { useTranslation } from 'react-i18next'

import { scheduleTargetIcon, scheduleTargetLink } from './schedule-links'

// The declared target's kind and link.
export function ScheduleTargetChip({ target }: { target: Schedule['target'] }) {
  const { t } = useTranslation()
  const { slug } = useTenant()
  const isPreset = target.kind === 'preset'
  return (
    <Stack alignItems="center" gap={1}>
      <Badge
        text={t(`schedules.target.${target.kind}`)}
        color={isPreset ? 'purple' : 'blue'}
        icon={scheduleTargetIcon[target.kind]}
      />
      <AppLink {...scheduleTargetLink(slug, target)} plain>
        {target.name ?? target.id}
      </AppLink>
    </Stack>
  )
}
