import type { Schemas, SharedRun } from '@api/types'
import { RenderedPackPage } from '@components/pack-pages/RenderedPackPage'
import { ReportSection, SimpleTable, SubTitle } from '@components/report/ReportPrimitives'
import { PackSteps } from '@components/runs/detail/PackRunTimeline'
import { css } from '@emotion/css'
import { Text, useStyles2 } from '@grafana/ui'
import { formatMetric } from '@helpers/format'
import { wordIn } from '@helpers/pack-texts'
import { isTerminal } from '@helpers/run-status'
import { useTranslation } from 'react-i18next'
import { HeadlineTiles, ReportHero } from './ReportSummary'

type Pack = NonNullable<SharedRun['pack']>
type Words = Schemas['PackRenderedPage']['texts']
type WordsByLanguage = NonNullable<Pack['texts']>

const getStyles = () => ({ key: css({ whiteSpace: 'nowrap' }) })

const noSelect = () => undefined

// The height of a chart in a published page, as on the run's results tab.
const panelHeight = 320

// A publication carries the words of every language; the reader sees their own.
function usePackWords(texts: WordsByLanguage | undefined): Words {
  const { i18n } = useTranslation()
  return texts?.[i18n.language.split('-')[0] === 'ru' ? 'ru' : 'en'] ?? texts?.en ?? {}
}

// The head of a package run's report: the test it ran, what it was given,
// and its measures as the test names them.
export function PackReportSummary({
  run,
  pack,
  title,
}: {
  run: SharedRun
  pack: Pack
  title?: string
}) {
  const { t, i18n } = useTranslation()
  const words = usePackWords(pack.texts)
  const lead: [string, string][] = [[t('public.summary.test'), pack.test]]
  const given = Object.entries(pack.inputs)
    .map(([key, value]) => `${words[`inputs.${key}`] ?? key}: ${value}`)
    .join(', ')
  if (given) lead.push([t('public.summary.inputs'), given])

  // A tile per measure the run recorded a value of, in the test's order.
  const recorded = run.summary.package_measures ?? {}
  const tiles = Object.entries(pack.measures).flatMap(([key, measure]) => {
    const value = recorded[key]
    if (!value) return []
    return [
      {
        label: words[`measures.${key}`] ?? key,
        value: formatMetric(value.value, measure.unit ?? value.unit),
        sub:
          value.better === 'higher'
            ? t('runs.compare.higherBetter')
            : t('runs.compare.lowerBetter'),
      },
    ]
  })

  return (
    <ReportHero run={run} name={title || wordIn(run.title, i18n.language) || pack.test} lead={lead}>
      {tiles.length > 0 ? (
        <HeadlineTiles tiles={tiles} />
      ) : (
        <Text color="secondary">{t('public.summary.noHeadline')}</Text>
      )}
    </ReportHero>
  )
}

// The report page of the test, as it stood when the run was published.
export function PackReportResults({
  page,
  texts,
  tabbed,
}: {
  page: Schemas['PackRenderedPage']
  texts: WordsByLanguage | undefined
  tabbed?: boolean
}) {
  const { t } = useTranslation()
  const words = usePackWords(texts)
  return (
    <ReportSection
      id="results"
      index={1}
      title={t('public.results.title')}
      hint={t('public.results.packHint')}
      tabbed={tabbed}
    >
      <RenderedPackPage
        page={{ ...page, texts: words }}
        path="report"
        selection={{}}
        onSelect={noSelect}
        height={panelHeight}
      />
    </ReportSection>
  )
}

// What a package run was: the test, the exact package files it pinned, what
// it was given, and the machines it ran on.
export function PackReportSetup({ pack, tabbed }: { pack: Pack; tabbed?: boolean }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const words = usePackWords(pack.texts)
  return (
    <ReportSection
      id="setup"
      index={2}
      title={t('public.setup.title')}
      hint={t('public.setup.packHint')}
      tabbed={tabbed}
    >
      <SubTitle>{t('public.summary.test')}</SubTitle>
      <SimpleTable>
        <tbody>
          <tr>
            <th>{t('public.setup.address')}</th>
            <td className="mono">{pack.test}</td>
          </tr>
          {pack.closure_sha256 && (
            <tr>
              <th>{t('public.setup.package')}</th>
              <td className="mono" title={pack.closure_sha256}>
                {pack.closure_sha256}
              </td>
            </tr>
          )}
        </tbody>
      </SimpleTable>
      <SubTitle>{t('public.summary.inputs')}</SubTitle>
      <SimpleTable>
        <thead>
          <tr>
            <th>{t('public.setup.input')}</th>
            <th>{t('public.setup.key')}</th>
            <th>{t('public.setup.value')}</th>
          </tr>
        </thead>
        <tbody>
          {Object.entries(pack.inputs).map(([key, value]) => (
            <tr key={key}>
              <td className={styles.key}>{words[`inputs.${key}`] ?? key}</td>
              <td className="mono">{key}</td>
              <td>{value}</td>
            </tr>
          ))}
        </tbody>
      </SimpleTable>
      {pack.machines.length > 0 && (
        <>
          <SubTitle>{t('public.setup.machines')}</SubTitle>
          <SimpleTable>
            <thead>
              <tr>
                <th>{t('report.stand.machine')}</th>
                <th>{t('report.stand.role')}</th>
                <th className="num">{t('report.stand.cpuRam')}</th>
                <th>{t('public.setup.type')}</th>
              </tr>
            </thead>
            <tbody>
              {pack.machines.map((m) => (
                <tr key={m.name}>
                  <td className="mono">{m.name}</td>
                  <td>{m.role}</td>
                  <td className="num">
                    {m.cpu !== undefined && m.memory_gb !== undefined
                      ? `${m.cpu} / ${m.memory_gb} GB`
                      : '—'}
                  </td>
                  <td>{m.instance_type ?? '—'}</td>
                </tr>
              ))}
            </tbody>
          </SimpleTable>
        </>
      )}
    </ReportSection>
  )
}

// How the run went: its steps, with the failure, the refusal and the alerts.
export function PackReportTimeline({
  pack,
  status,
  tabbed,
}: {
  pack: Pack
  status: SharedRun['status']
  tabbed?: boolean
}) {
  const { t } = useTranslation()
  const words = usePackWords(pack.texts)
  return (
    <ReportSection
      id="timeline"
      index={3}
      title={t('public.timeline.title')}
      hint={t('public.timeline.packHint')}
      tabbed={tabbed}
    >
      <PackSteps timeline={pack.timeline} terminal={isTerminal(status)} texts={words} phases />
    </ReportSection>
  )
}
