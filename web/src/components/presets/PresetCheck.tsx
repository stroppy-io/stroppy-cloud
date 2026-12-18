import { packRunMutations } from '@api/queries/pack-runs'
import { presetQueries } from '@api/queries/presets'
import type { Schemas } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { SectionTitle } from '@app/PageHeader'
import { KeyValueList } from '@components/KeyValueList'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Button,
  Icon,
  IconButton,
  LoadingPlaceholder,
  Stack,
  Text,
  Tooltip,
  useStyles2,
} from '@grafana/ui'
import { formatDuration } from '@helpers/format'
import { machineShape } from '@helpers/machine'
import { quotaAmount, quotaTitle, quotaValue } from '@helpers/quotas'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

// What a launch of the saved preset would take, read from admission now:
// the stand it creates, the quotas it is checked against, how long it is
// expected to run. A refusal is said in the package's words (`texts`).
const getStyles = (theme: GrafanaTheme2) => ({
  ready: css({ color: theme.colors.success.text }),
})

export function PresetCheck({
  slug,
  id,
  draft,
  texts,
}: {
  slug: string
  id: string
  draft?: Schemas['PackRunInput']
  texts: ReadonlyMap<string, string>
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const [nonce] = useState(() => crypto.randomUUID())
  const saved = presetQueries.validation(slug, id)
  const check = useQuery(
    draft
      ? {
          queryKey: [...saved.queryKey, nonce],
          queryFn: ({ signal }) => packRunMutations.validate(slug, draft, signal),
          enabled: false,
          gcTime: 0,
          retry: false,
        }
      : saved
  )
  if (draft && check.isPending && !check.isFetching)
    return (
      <Button variant="secondary" icon="check-circle" onClick={() => void check.refetch()}>
        {t('packs.launch.validate')}
      </Button>
    )

  if (check.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (check.isError || !check.data) {
    return (
      <ErrorState error={check.error} texts={texts} onRetry={() => void check.refetch()} compact />
    )
  }

  const report = check.data
  const zones = new Map<string, typeof report.quotas.quotas>()
  for (const quota of report.quotas.quotas) {
    const zone = quota.zone ?? ''
    const group = zones.get(zone)
    if (group) group.push(quota)
    else zones.set(zone, [quota])
  }
  return (
    <Stack direction="column" gap={2}>
      <Stack justifyContent="space-between" alignItems="center">
        <SectionTitle>{t('presets.check.title')}</SectionTitle>
        <Tooltip content={t('common.actions.refresh')}>
          <IconButton
            name="sync"
            onClick={() => void check.refetch()}
            aria-label={t('common.actions.refresh')}
          />
        </Tooltip>
      </Stack>
      <Stack gap={1} alignItems="center">
        <Icon name="check-circle" className={styles.ready} />
        <Text weight="medium">{t('presets.check.ready')}</Text>
      </Stack>
      <KeyValueList
        items={[
          ...(report.expected_ms
            ? [
                {
                  label: t('presets.check.duration'),
                  value: formatDuration(report.expected_ms / 1000),
                },
              ]
            : []),
          ...report.topology.roles
            .filter((role) => role.count > 0)
            .map((role) => ({
              label: role.key,
              value:
                role.created === role.count
                  ? t('presets.check.created', {
                      count: role.count,
                      machine: machineShape(t, role),
                    })
                  : role.created === 0
                    ? t('presets.check.borrowed', { count: role.count })
                    : t('presets.check.mixed', {
                        created: role.created,
                        borrowed: role.count - role.created,
                        machine: machineShape(t, role),
                      }),
            })),
        ]}
      />
      {report.quotas.quotas.length > 0 && (
        <details>
          <summary>
            {t('presets.check.quotas')} ({report.quotas.quotas.length})
          </summary>
          {[...zones].map(([zone, items]) => (
            <KeyValueList
              key={zone}
              title={zone || t('presets.check.general')}
              items={items.map((quota) => ({
                label: quotaTitle(quota),
                value: (
                  <span title={`${quota.used} / ${quota.limit} ${quota.unit ?? ''}`}>
                    {quotaValue(quota, quota.used)} / {quotaAmount(quota, quota.limit)}
                  </span>
                ),
              }))}
            />
          ))}
        </details>
      )}
    </Stack>
  )
}
