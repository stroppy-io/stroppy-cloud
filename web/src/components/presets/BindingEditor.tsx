import { standQueries } from '@api/queries/stands'
import { Combobox } from '@components/Combobox'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, Field, Input, MultiCombobox, Stack, Text, Tooltip, useStyles2 } from '@grafana/ui'
import { selectedValues } from '@helpers/time-range'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  type Binding,
  bindingOf,
  type ExternalBinding,
  patchEntry,
  renameEntry,
  type StandBinding,
} from './preset-model'

// Where a test's roles and resources run when the provider creates them
// for the run: a role on the machines of an existing stand, a resource at an
// endpoint the tenant owns. A role left out is created at the launch.
const getStyles = (theme: GrafanaTheme2) => ({
  row: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0,1fr) minmax(0,1fr) minmax(0,1.5fr) auto',
    alignItems: 'start',
    gap: theme.spacing(1.5),
    '& > *': { minWidth: 0, marginBottom: 0 },
    '& > div > :first-child': { minHeight: theme.spacing(3), marginBottom: 0 },
    '& > button': { marginTop: theme.spacing(3) },
    '&[data-external]': { gridTemplateColumns: 'minmax(0,1fr) minmax(0,2.5fr) auto' },
  }),
})
export function BindingEditor({
  slug,
  value,
  onChange,
  disabled,
}: {
  slug: string
  value: Binding
  onChange: (next: Binding) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const stands = useQuery(standQueries.list(slug))
  const list = stands.data?.data ?? []
  const bound = value.stands ?? {}
  const external = value.external ?? {}
  const boundEntries = Object.entries(bound)
  const externalEntries = Object.entries(external)

  const setStands = (next: Record<string, StandBinding>) =>
    onChange(bindingOf({ ...value, stands: next }))
  const setExternal = (next: Record<string, ExternalBinding>) =>
    onChange(bindingOf({ ...value, external: next }))

  // The machines a role may be placed on: those of the stand it names.
  const machinesOf = (stand: string) =>
    (list.find((candidate) => candidate.name === stand)?.machines ?? []).map(
      (machine) => machine.name
    )

  return (
    <Stack direction="column" gap={2}>
      <Text weight="medium">{t('presets.binding.stands')}</Text>
      {stands.isError && <Text color="error">{t('presets.binding.standsUnavailable')}</Text>}
      {boundEntries.map(([role, binding]) => (
        <div key={role} className={styles.row}>
          <Field label={t('presets.binding.role')} disabled={disabled}>
            <Input
              value={role}
              onChange={(e) => setStands(renameEntry(boundEntries, role, e.currentTarget.value))}
            />
          </Field>
          <Field label={t('presets.binding.stand')} disabled={disabled || list.length === 0}>
            <Combobox
              value={binding.stand || null}
              options={list.map((stand) => ({ value: stand.name, label: stand.name }))}
              onChange={(option) =>
                setStands(
                  patchEntry(boundEntries, role, {
                    ...binding,
                    stand: option?.value ?? '',
                    machines: [],
                  })
                )
              }
            />
          </Field>
          <Field
            label={
              <Tooltip content={t('presets.binding.machinesHint')}>
                <span>{t('presets.binding.machines')}</span>
              </Tooltip>
            }
            disabled={disabled}
          >
            <MultiCombobox
              placeholder={t('presets.binding.allMachines')}
              value={binding.machines ?? []}
              options={machinesOf(binding.stand).map((name) => ({ label: name, value: name }))}
              onChange={(options) =>
                setStands(
                  patchEntry(boundEntries, role, {
                    ...binding,
                    machines: selectedValues(options),
                  })
                )
              }
            />
          </Field>
          <Button
            variant="secondary"
            fill="text"
            type="button"
            icon="trash-alt"
            tooltip={t('common.actions.remove')}
            aria-label={t('common.actions.remove')}
            disabled={disabled}
            onClick={() => setStands(patchEntry(boundEntries, role, undefined))}
          />
        </div>
      ))}
      <div>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          icon="plus"
          disabled={disabled || list.length === 0}
          onClick={() =>
            setStands(
              patchEntry(boundEntries, t('presets.binding.newRole'), { stand: list[0].name })
            )
          }
        >
          {t('presets.binding.addStand')}
        </Button>
      </div>

      <Text weight="medium">{t('presets.binding.external')}</Text>
      {externalEntries.map(([name, resource]) => (
        <div key={name} className={styles.row} data-external>
          <Field label={t('presets.binding.resource')} disabled={disabled}>
            <Input
              value={name}
              onChange={(e) =>
                setExternal(renameEntry(externalEntries, name, e.currentTarget.value))
              }
            />
          </Field>
          <Field label={t('presets.binding.endpoint')} disabled={disabled}>
            <Input
              value={resource.endpoint}
              onChange={(e) =>
                setExternal(
                  patchEntry(externalEntries, name, {
                    ...resource,
                    endpoint: e.currentTarget.value,
                  })
                )
              }
            />
          </Field>
          <Button
            variant="secondary"
            fill="text"
            type="button"
            icon="trash-alt"
            tooltip={t('common.actions.remove')}
            aria-label={t('common.actions.remove')}
            disabled={disabled}
            onClick={() => setExternal(patchEntry(externalEntries, name, undefined))}
          />
        </div>
      ))}
      <div>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          icon="plus"
          disabled={disabled}
          onClick={() => setExternal(patchEntry(externalEntries, 'resource', { endpoint: '' }))}
        >
          {t('presets.binding.addExternal')}
        </Button>
      </div>
    </Stack>
  )
}
