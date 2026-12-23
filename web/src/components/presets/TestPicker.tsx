import { ErrorState } from '@app/ErrorState'
import { Combobox } from '@components/Combobox'
import { Alert, Field, Stack } from '@grafana/ui'
import { wordIn } from '@helpers/pack-texts'
import { newestLine, onMajorLine, type TestAddress, testName } from '@helpers/test-address'
import { useTranslation } from 'react-i18next'
import { useTestSource } from './useTestSource'

const majorOf = (version: string) => version.split('.')[0]

// The test a preset runs, chosen in two steps: the test and its release
// line. A major line (`v1`) follows the stable releases of the test; an
// exact release pins one.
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
  const { t, i18n } = useTranslation()
  const source = useTestSource(slug, value)
  const at = value

  // A new test starts on its newest major line, on the release it has.
  const pickTest = (address: string) => {
    const test = source.choices.find((choice) => testName(choice.test) === address)?.test
    const line = test && newestLine(test)
    if (!line) return onChange(undefined)
    onChange({ owner: test.owner, name: test.name, line })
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
    <Stack direction="column" gap={0}>
      <Field label={t('presets.test.test')} disabled={disabled || source.loading}>
        <Combobox
          value={at ? testName(at) : null}
          options={source.choices.map(({ test }) => ({
            value: testName(test),
            label: wordIn(test.title, i18n.language) || testName(test),
            description: testName(test),
          }))}
          onChange={(option) => pickTest(option?.value ?? '')}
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
              if (option?.value) onChange({ ...at, line: option.value })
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
