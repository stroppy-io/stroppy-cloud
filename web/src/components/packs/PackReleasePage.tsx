import { packQueries } from '@api/queries/packs'
import type { Schemas } from '@api/types'
import { AppLink } from '@app/AppLink'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { KeyValueList } from '@components/KeyValueList'
import { cardInputs, requiresRun } from '@components/pack-pages/card'
import type { PageTabs } from '@components/pack-pages/layout'
import { PackDataWidget } from '@components/pack-pages/PackDataWidget'
import { PackPageLayout } from '@components/pack-pages/PackPageLayout'
import type { PageFrames } from '@components/pack-pages/widget-frames'
import {
  Alert,
  Badge,
  Button,
  Card,
  Combobox,
  EmptyState,
  Input,
  LoadingPlaceholder,
  Stack,
  Text,
} from '@grafana/ui'
import { packRowCells } from '@helpers/pack-rows'
import { testTexts } from '@helpers/pack-texts'
import { useTenant } from '@hooks/useTenant'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { type ComponentProps, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PackLaunchDrawer } from './PackLaunchDrawer'

const noRun: PageFrames = new Map()
const noTexts: ReadonlyMap<string, string> = new Map()

type Address = { slug: string; owner: string; name: string; version: string }
export function PackReleasePage({
  address,
  selection,
  onSelect,
}: {
  address: Address
  selection: PageTabs
  onSelect: (next: PageTabs) => void
}) {
  const { slug, owner, name, version } = address
  const { t, i18n } = useTranslation()
  const navigate = useNavigate()
  const { can } = useTenant()
  const [query, setQuery] = useState('')
  const [launch, setLaunch] = useState<Schemas['PackTestManifest']>()
  const versions = useQuery(packQueries.detail(slug, owner, name)).data?.versions
  const release = useQuery(packQueries.release(slug, owner, name, version))
  const pkg = release.data
  const dictionary = useQuery({
    ...packQueries.texts(slug, owner, name, version, i18n.language),
    enabled: !!pkg?.manifest.locales && !!pkg?.tests.length,
  })
  if (release.isError)
    return (
      <Page width="wide">
        <ErrorState error={release.error} onRetry={() => void release.refetch()} />
      </Page>
    )
  const tests = (texts: ReadonlyMap<string, string>) => {
    if (!pkg) return null
    const needle = query.trim().toLowerCase()
    const visible = pkg.tests
      .map((test) => ({ test, words: testTexts(texts, test.key) }))
      .filter(({ test, words }) =>
        `${test.key} ${words.get(`tests.${test.key}`) ?? ''}`.toLowerCase().includes(needle)
      )
    return (
      <Stack direction="column" gap={1}>
        {pkg && pkg.tests.length > 1 && (
          <Input
            aria-label={t('packs.release.search')}
            placeholder={t('packs.release.search')}
            value={query}
            onChange={(e) => setQuery(e.currentTarget.value)}
          />
        )}
        {!visible.length && <Text color="secondary">{t('packs.release.notFound')}</Text>}
        {visible.map(({ test, words }) => (
          <TestCard
            key={test.key}
            test={test}
            texts={words}
            selection={selection}
            onSelect={onSelect}
            onLaunch={can('run') && !pkg.yanked ? () => setLaunch(test) : undefined}
          />
        ))}
      </Stack>
    )
  }
  return (
    <Page width="wide" fill>
      <PageHeader
        title={`${owner}/${name} · ${version}`}
        subtitle={t('packs.release.title')}
        badge={pkg?.yanked && <Badge color="orange" text={t('packs.release.yanked')} />}
        actions={
          <Stack alignItems="center" gap={2} wrap="wrap">
            {versions && versions.length > 1 && (
              <Combobox
                aria-label={t('packs.list.columns.versions')}
                value={version}
                options={versions.map((v) => ({ value: v.version, label: v.version }))}
                onChange={(v) =>
                  void navigate({
                    to: '/t/$slug/packs/$owner/$name/$version',
                    params: { ...address, version: v.value },
                    search: {},
                  })
                }
              />
            )}
            <AppLink to="/t/$slug/packs/edit" params={{ slug }} search={{ owner, name, version }}>
              {t('packs.list.edit')}
            </AppLink>
          </Stack>
        }
      />
      <PageFill scroll>
        {!pkg ? (
          <LoadingPlaceholder text={t('common.misc.loading')} />
        ) : !pkg.tests.length ? (
          <EmptyState variant="completed" message={t('packs.release.noTests')} />
        ) : !pkg.manifest.locales ? (
          tests(noTexts)
        ) : dictionary.isError ? (
          <ErrorState error={dictionary.error} onRetry={() => void dictionary.refetch()} />
        ) : dictionary.isPending ? (
          <LoadingPlaceholder text={t('common.misc.loading')} />
        ) : !dictionary.data ? (
          <Alert severity="error" title={t('packs.release.badLocale')} />
        ) : (
          tests(dictionary.data)
        )}
      </PageFill>
      {launch && (
        <PackLaunchDrawer
          address={address}
          test={launch}
          texts={dictionary.data ?? noTexts}
          onClose={() => setLaunch(undefined)}
        />
      )}
    </Page>
  )
}

function TestCard({
  test,
  texts,
  selection,
  onSelect,
  onLaunch,
}: {
  test: Schemas['PackTestManifest']
  texts: ReadonlyMap<string, string>
  selection: PageTabs
  onSelect: (next: PageTabs) => void
  onLaunch?: () => void
}) {
  const { t } = useTranslation()
  const inputs = useMemo(() => cardInputs(test.inputs, test.schema), [test])
  const card = test.pages.card
  const row = useMemo(() => packRowCells(test.pages.row), [test])
  const [preview, setPreview] = useState(false)
  const layout: Pick<
    ComponentProps<typeof PackPageLayout>,
    'leaf' | 'title' | 'selection' | 'onSelect'
  > = {
    selection,
    onSelect,
    title: (kind, key) => texts.get(`${kind === 'section' ? 'sections' : 'tabs'}.${key}`) ?? key,
    leaf: (widget) => (
      <PackDataWidget
        widget={widget}
        texts={texts}
        locals={{ input: inputs }}
        description={test.pack.description}
        batch={noRun}
        height={200}
      />
    ),
  }

  return (
    <Card>
      <Card.Heading>{texts.get(`tests.${test.key}`) ?? test.key}</Card.Heading>
      <Card.Meta>{`${test.pack.name}@${test.pack.version}/${test.key}`}</Card.Meta>
      {onLaunch && (
        <Card.Actions>
          <Button variant="secondary" icon="play" onClick={onLaunch}>
            {t('packs.launch.action')}
          </Button>
        </Card.Actions>
      )}
      <Card.Description>
        <details
          open={
            Object.keys(selection ?? {}).some((path) => path.startsWith(`${test.key}/`)) ||
            undefined
          }
        >
          <summary>
            <Text color="link">{t('packs.release.details')}</Text>
          </summary>
          {card ? (
            <PackPageLayout {...layout} widget={card} path={`${test.key}/card`} />
          ) : (
            <Alert severity="error" title={t('packs.release.noCard')} />
          )}
          {row.size > 0 && (
            <details onToggle={(event) => setPreview(event.currentTarget.open)}>
              <summary>{t('packs.release.preview')}</summary>
              {preview && (
                <KeyValueList
                  items={Array.from(row, ([column, widget]) => ({
                    label: texts.get(`columns.${column}`) ?? column,
                    value: requiresRun(widget) ? (
                      t('packs.pages.runData')
                    ) : (
                      <PackPageLayout
                        {...layout}
                        path={`${test.key}/row/${column}`}
                        widget={widget}
                      />
                    ),
                  }))}
                />
              )}
            </details>
          )}
        </details>
      </Card.Description>
    </Card>
  )
}
