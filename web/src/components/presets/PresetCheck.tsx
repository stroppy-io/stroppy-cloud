import { presetQueries } from '@api/queries/presets'
import { ErrorState } from '@app/ErrorState'
import { SectionTitle } from '@app/PageHeader'
import { KeyValueList } from '@components/KeyValueList'
import { PackCPUWarnings } from '@components/PackCPUWarnings'
import { IconButton, LoadingPlaceholder, Stack, Text, Tooltip } from '@grafana/ui'
import { formatDuration, formatNumber } from '@helpers/format'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

// What a launch of the saved preset would take, read from admission now:
// the stand it creates, the quotas it is checked against, how long it is
// expected to run. A refusal is said in the package's words (`texts`).
export function PresetCheck({
  slug,
  id,
  texts,
}: {
  slug: string
  id: string
  texts: ReadonlyMap<string, string>
}) {
  const { t } = useTranslation()
  const check = useQuery(presetQueries.validation(slug, id))

  if (check.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (check.isError || !check.data) {
    return (
      <ErrorState error={check.error} texts={texts} onRetry={() => void check.refetch()} compact />
    )
  }

  const report = check.data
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
      {report.expected_ms !== undefined && report.expected_ms > 0 && (
        <Text color="secondary">
          {t('presets.check.expected', { duration: formatDuration(report.expected_ms / 1000) })}
        </Text>
      )}
      <KeyValueList
        title={t('presets.check.topology')}
        items={report.topology.roles.map((role) => ({
          label: role.key,
          value:
            role.created === role.count
              ? `${role.count} × ${role.size}`
              : t('presets.check.bound', {
                  count: role.count,
                  size: role.size,
                  created: role.created,
                }),
        }))}
      />
      <PackCPUWarnings warnings={report.topology.warnings} />
      {report.quotas.quotas.length > 0 && (
        <KeyValueList
          title={t('presets.check.quotas')}
          items={report.quotas.quotas.map((quota) => ({
            label: `${quota.title ?? quota.name}${quota.zone ? ` · ${quota.zone}` : ''}`,
            value: `${formatNumber(quota.used, 0)} / ${formatNumber(quota.limit, 0)} ${quota.unit ?? ''}`,
          }))}
        />
      )}
    </Stack>
  )
}
