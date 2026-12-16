import type { Example } from '@api/types'
import { ChoiceCard } from '@components/ChoiceCard'
import { inputEntries } from '@helpers/test-address'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

// One example: what it does, the test it runs and the inputs it starts
// with — so the choice is made on the card, not after saving it.
export function ExampleCard({
  example,
  actions,
  inputName = (key) => key,
}: {
  example: Example
  actions: ReactNode
  // The package's word for an input, by its key.
  inputName?: (key: string) => string
}) {
  const { t } = useTranslation()
  return (
    <ChoiceCard
      title={t(`examples.items.${example.id}.title`)}
      meta={example.test}
      description={t(`examples.items.${example.id}.description`)}
      values={inputEntries(example.inputs).map(([key, value]) => [inputName(key), value])}
      actions={actions}
    />
  )
}
