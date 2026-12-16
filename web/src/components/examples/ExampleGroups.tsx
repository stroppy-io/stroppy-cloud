import type { Example } from '@api/types'
import { choiceGrid } from '@components/ChoiceCard'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Stack, Text, useStyles2 } from '@grafana/ui'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ExampleCard } from './ExampleCard'
import { byUse } from './example-model'

const getStyles = (theme: GrafanaTheme2) => ({
  groups: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(4),
    paddingBottom: theme.spacing(2),
  }),
  grid: choiceGrid(theme),
})

// The examples under what they are for: a quick check first, then the
// measurements, then the analytic loads.
export function ExampleGroups({
  examples,
  actions,
  inputName,
}: {
  examples: readonly Example[]
  actions: (example: Example) => ReactNode
  // The package's word for an input of a test, by its key.
  inputName?: (test: string, key: string) => string
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  return (
    <div className={styles.groups}>
      {byUse(examples).map(([use, group]) => (
        <section key={use} aria-labelledby={`examples-${use}`}>
          <Stack direction="column" gap={2}>
            <Stack direction="column" gap={0.5}>
              <Text element="h2" variant="h4" id={`examples-${use}`}>
                {t(`examples.uses.${use}`)}
              </Text>
              <Text color="secondary">{t(`examples.useHints.${use}`)}</Text>
            </Stack>
            <div className={styles.grid}>
              {group.map((example) => (
                <ExampleCard
                  key={example.id}
                  example={example}
                  actions={actions(example)}
                  inputName={inputName && ((key) => inputName(example.test, key))}
                />
              ))}
            </div>
          </Stack>
        </section>
      ))}
    </div>
  )
}
