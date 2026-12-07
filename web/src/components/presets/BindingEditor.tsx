import { standQueries } from '@api/queries/stands'
import {
  Button,
  Combobox,
  IconButton,
  InlineField,
  Input,
  MultiCombobox,
  Stack,
  Text,
} from '@grafana/ui'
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
  const stands = useQuery(standQueries.list(slug))
  const list = stands.data?.data ?? []
  const bound = value.stands ?? {}
  const external = value.external ?? {}
  const boundEntries = Object.entries(bound)
  const externalEntries = Object.entries(external)

  const setStands = (next: Record<string, StandBinding>) => onChange(bindingOf(next, external))
  const setExternal = (next: Record<string, ExternalBinding>) => onChange(bindingOf(bound, next))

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
        <Stack key={role} alignItems="flex-end" wrap="wrap" gap={1}>
          <InlineField label={t('presets.binding.role')} disabled={disabled}>
            <Input
              value={role}
              onChange={(e) => setStands(renameEntry(boundEntries, role, e.currentTarget.value))}
            />
          </InlineField>
          <InlineField label={t('presets.binding.stand')} disabled={disabled || list.length === 0}>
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
          </InlineField>
          <InlineField
            label={t('presets.binding.machines')}
            tooltip={t('presets.binding.machinesHint')}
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
          </InlineField>
          <IconButton
            name="trash-alt"
            tooltip={t('common.actions.remove')}
            aria-label={t('common.actions.remove')}
            disabled={disabled}
            onClick={() => setStands(patchEntry(boundEntries, role, undefined))}
          />
        </Stack>
      ))}
      <div>
        <Button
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
        <Stack key={name} alignItems="flex-end" wrap="wrap" gap={1}>
          <InlineField label={t('presets.binding.resource')} disabled={disabled}>
            <Input
              value={name}
              onChange={(e) =>
                setExternal(renameEntry(externalEntries, name, e.currentTarget.value))
              }
            />
          </InlineField>
          <InlineField label={t('presets.binding.endpoint')} disabled={disabled}>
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
          </InlineField>
          <IconButton
            name="trash-alt"
            tooltip={t('common.actions.remove')}
            aria-label={t('common.actions.remove')}
            disabled={disabled}
            onClick={() => setExternal(patchEntry(externalEntries, name, undefined))}
          />
        </Stack>
      ))}
      <div>
        <Button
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
