import type { Schemas } from '@api/types'
import { KeyValueList } from '@components/KeyValueList'
import { cardInputs, inputRows } from '@components/pack-pages/card'
import { PartsList } from '@components/packs/PartsList'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { useStyles2 } from '@grafana/ui'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

const getStyles = (theme: GrafanaTheme2) => ({
  body: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 3fr) minmax(280px, 2fr)',
    gap: theme.spacing(4),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  column: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(3), minWidth: 0 }),
  heading: css({
    margin: 0,
    fontSize: theme.typography.body.fontSize,
    fontWeight: theme.typography.fontWeightMedium,
  }),
  list: css({ margin: theme.spacing(1, 0, 0), paddingLeft: theme.spacing(2.5) }),
  about: css({ margin: 0, maxWidth: '75ch' }),
})

// What a test is before it runs: what it does, the parameters its form
// starts with and the packages it is put together from.
export function TestOverview({
  slug,
  release,
  test,
  texts,
}: {
  slug: string
  release: Schemas['PackRelease']
  test: Schemas['PackTestManifest']
  texts: ReadonlyMap<string, string>
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const inputs = useMemo(
    () =>
      cardInputs(test.inputs, test.schema, {
        texts,
        yes: t('common.misc.yes'),
        no: t('common.misc.no'),
      }),
    [test, texts, t]
  )
  const about = texts.get('about')
  return (
    <div className={styles.body}>
      <div className={styles.column}>
        {about && <p className={styles.about}>{about}</p>}
        {inputs.size > 0 && (
          <KeyValueList title={t('tests.defaults')} items={inputRows(inputs, texts)} />
        )}
      </div>
      <div className={styles.column}>
        {test.steps.length > 0 && (
          <WordList
            title={t('tests.steps')}
            words={test.steps.map((step) => texts.get(`steps.${step.key}`) ?? step.key)}
          />
        )}
        {test.measures.length > 0 && (
          <WordList
            title={t('tests.measures')}
            words={test.measures.map((one) => texts.get(`measures.${one.key}`) ?? one.key)}
          />
        )}
        <PartsList slug={slug} release={release} title={t('tests.parts')} />
      </div>
    </div>
  )
}

function WordList({ title, words }: { title: string; words: readonly string[] }) {
  const styles = useStyles2(getStyles)
  return (
    <section>
      <h3 className={styles.heading}>{title}</h3>
      <ul className={styles.list}>
        {words.map((word) => (
          <li key={word}>{word}</li>
        ))}
      </ul>
    </section>
  )
}
