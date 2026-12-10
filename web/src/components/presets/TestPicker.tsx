import { ErrorState } from '@app/ErrorState'
import { Alert, Combobox, Field, Stack } from '@grafana/ui'
import { onMajorLine, type TestAddress } from '@helpers/test-address'
import { useTranslation } from 'react-i18next'
import { useTestSource } from './useTestSource'

const majorOf = (version: string) => version.split('.')[0]

// The test a preset runs, chosen in three steps: the package, its release
// line and the test's key. A major line (`v1`) follows the stable releases
// of the package; an exact release pins one. A package or line just chosen
// names no key yet: the form runs the release's first test until one is.
export function TestPicker({
  slug,
  value,
  onChange,
  disabled,
}: {
  slug: string
  value: TestAddress | undefined
  onChange: (next: TestAddress | undefined) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const source = useTestSource(slug, value)
  const at = value

  // A new package starts on its newest major line, on the release it has.
  const pickPackage = (address: string) => {
    const pkg = source.packs.find((p) => `${p.owner}/${p.name}` === address)
    if (!pkg) return onChange(undefined)
    const first = pkg.latest || pkg.versions[0]?.version
    if (!first) return onChange(undefined)
    const line = pkg.latest ? `v${majorOf(pkg.latest)}` : first
    onChange({ owner: pkg.owner, name: pkg.name, line, key: '' })
  }

  const lines = [...new Set(source.versions.map((version) => `v${majorOf(version.version)}`))].map(
    (line) => {
      const stable = source.versions.find(
        (version) =>
          !version.prerelease && !version.yanked && `v${majorOf(version.version)}` === line
      )
      return {
        value: line,
        label: line,
        description: stable
          ? t('presets.test.follows', { version: stable.version })
          : t('presets.test.noStable'),
      }
    }
  )

  return (
    <Stack direction="column" gap={1}>
      <Field
        label={t('presets.test.package')}
        description={t('presets.test.packageHint')}
        disabled={disabled || source.loading}
      >
        <Combobox
          value={at ? `${at.owner}/${at.name}` : null}
          options={source.packs.map((pkg) => ({
            value: `${pkg.owner}/${pkg.name}`,
            label: `${pkg.owner}/${pkg.name}`,
          }))}
          onChange={(option) => pickPackage(option?.value ?? '')}
        />
      </Field>
      {at && (
        <Field label={t('presets.test.line')} disabled={disabled}>
          <Combobox
            value={at.line}
            options={[
              ...lines,
              ...source.versions.map((version) => ({
                value: version.version,
                label: version.version,
                description: version.yanked
                  ? t('presets.test.yanked')
                  : version.prerelease
                    ? t('presets.test.prerelease')
                    : undefined,
              })),
            ]}
            onChange={(option) => {
              if (option?.value) onChange({ ...at, line: option.value, key: '' })
            }}
          />
        </Field>
      )}
      {at && (
        <Field label={t('presets.test.key')} disabled={disabled || !source.release}>
          <Combobox
            value={source.test?.key ?? null}
            options={source.tests.map((test) => ({
              value: test.key,
              label: source.texts.get(`tests.${test.key}`) ?? test.key,
              description: test.key,
            }))}
            onChange={(option) => {
              if (option?.value) onChange({ ...at, key: option.value })
            }}
          />
        </Field>
      )}
      {at && source.noStableRelease && (
        <Alert severity="warning" title={t('presets.test.noStableRelease')} />
      )}
      {at && !onMajorLine(at) && source.release?.yanked && (
        <Alert severity="warning" title={t('presets.test.yankedRelease')} />
      )}
      {at && source.error && <ErrorState error={source.error} compact />}
    </Stack>
  )
}
