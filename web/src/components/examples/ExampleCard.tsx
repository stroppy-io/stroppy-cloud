import type { Example } from '@api/types'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Badge, type BadgeColor, Button, Stack, Text, useStyles2 } from '@grafana/ui'
import { inputEntries } from '@helpers/test-address'
import { useTranslation } from 'react-i18next'
import type { USES } from './example-model'

const USE_COLOR: Record<(typeof USES)[number], BadgeColor> = {
  smoke: 'green',
  benchmark: 'blue',
  analytics: 'purple',
}

const getStyles = (theme: GrafanaTheme2) => ({
  card: css({
    display: 'flex',
    flexDirection: 'column',
    padding: theme.spacing(2),
    border: `1px solid ${theme.colors.border.medium}`,
    borderRadius: theme.shape.radius.default,
    background: theme.colors.background.secondary,
    gap: theme.spacing(1.5),
  }),
  code: css({
    fontFamily: theme.typography.fontFamilyMonospace,
    fontSize: theme.typography.bodySmall.fontSize,
    color: theme.colors.text.secondary,
    overflowWrap: 'anywhere',
  }),
  chip: css({
    padding: `${theme.spacing(0.25)} ${theme.spacing(0.75)}`,
    border: `1px solid ${theme.colors.border.weak}`,
    borderRadius: theme.shape.radius.pill,
    fontSize: theme.typography.bodySmall.fontSize,
    whiteSpace: 'nowrap',
  }),
  chipKey: css({ color: theme.colors.text.secondary }),
  // The actions sit at the bottom of every card of a row.
  actions: css({ marginTop: 'auto' }),
})

// One example of the gallery: what it is for, what it runs and with which
// inputs — so the choice is made on the card, not after saving it.
export function ExampleCard({
  example,
  engine,
  enabled,
  onSave,
  onRun,
}: {
  example: Example
  engine: string
  enabled: boolean
  onSave: () => void
  onRun: () => void
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const inputs = inputEntries(example.inputs)

  return (
    <article className={styles.card} aria-label={t(`examples.items.${example.id}.title`)}>
      <Stack gap={1} wrap="wrap">
        <Badge text={t(`examples.uses.${example.use}`)} color={USE_COLOR[example.use]} />
        {example.db_kind && <Badge text={engine} color="darkgrey" />}
      </Stack>
      <Stack direction="column" gap={0.5}>
        <Text element="h3" weight="medium">
          {t(`examples.items.${example.id}.title`)}
        </Text>
        <Text color="secondary">{t(`examples.items.${example.id}.description`)}</Text>
      </Stack>
      <Stack direction="column" gap={0.5}>
        <Text variant="bodySmall" color="secondary">
          {t('examples.card.test')}
        </Text>
        <code className={styles.code}>{example.test}</code>
      </Stack>
      {inputs.length > 0 && (
        <Stack direction="column" gap={0.5}>
          <Text variant="bodySmall" color="secondary">
            {t('examples.card.inputs')}
          </Text>
          <Stack gap={0.5} wrap="wrap">
            {inputs.map(([key, value]) => (
              <span key={key} className={styles.chip}>
                <span className={styles.chipKey}>{key}</span> {value}
              </span>
            ))}
          </Stack>
        </Stack>
      )}
      <div className={styles.actions}>
        <Stack gap={1}>
          <Button size="sm" icon="save" disabled={!enabled} onClick={onSave}>
            {t('examples.actions.clone')}
          </Button>
          <Button size="sm" variant="secondary" icon="play" disabled={!enabled} onClick={onRun}>
            {t('examples.actions.quickRun')}
          </Button>
        </Stack>
      </div>
    </article>
  )
}
