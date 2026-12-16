import { SectionTitle } from '@app/PageHeader'
import { CodeBlock } from '@components/CodeBlock'
import { KeyValueList } from '@components/KeyValueList'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Stack, Text, useStyles2 } from '@grafana/ui'
import { toYaml } from '@helpers/yaml'
import { useRun } from '@hooks/useRun'
import { useTenant } from '@hooks/useTenant'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  panel: css({
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.primary,
    padding: theme.spacing(2),
    minWidth: 0,
  }),
})

export function RunSpecTab({ id }: { id: string }) {
  const styles = useStyles2(getStyles)
  const { t } = useTranslation()
  const { slug } = useTenant()
  const run = useRun(slug, id).data
  if (!run?.pack) return null

  const spec = run.pack_spec
  return (
    <section className={styles.panel}>
      <Stack direction="column" gap={2}>
        <SectionTitle>{t('runs.spec.runSpec')}</SectionTitle>
        <KeyValueList items={[{ label: t('runs.packTest'), value: run.pack.test }]} />
        <SectionTitle>{t('runs.spec.packInputs')}</SectionTitle>
        {spec && Object.keys(spec.inputs).length > 0 ? (
          <KeyValueList
            items={Object.entries(spec.inputs)
              .sort(([a], [b]) => a.localeCompare(b))
              .map(([label, value]) => ({ label, value }))}
          />
        ) : (
          <Text color="secondary">{t('runs.spec.packNoInputs')}</Text>
        )}
        <SectionTitle>{t('runs.spec.packTopology')}</SectionTitle>
        {spec?.topology ? (
          <CodeBlock>{toYaml(spec.topology)}</CodeBlock>
        ) : (
          <Text color="secondary">{t('runs.spec.packNoTopology')}</Text>
        )}
        <details>
          <summary>{t('runs.packDigest')}</summary>
          <CodeBlock>{run.pack.closure_sha256}</CodeBlock>
        </details>
        <SectionTitle>{t('runs.spec.packBindings')}</SectionTitle>
        {spec?.stands || spec?.external_resources?.length ? (
          <CodeBlock>
            {toYaml({
              stands: spec.stands ?? {},
              external_resources: spec.external_resources ?? [],
            })}
          </CodeBlock>
        ) : (
          <Text color="secondary">{t('runs.spec.packNoBindings')}</Text>
        )}
      </Stack>
    </section>
  )
}
