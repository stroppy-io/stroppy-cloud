import { packRunQueries } from '@api/queries/pack-runs'
import type { Schemas } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Button, Field, Input, LoadingPlaceholder, Stack, Text, useStyles2 } from '@grafana/ui'
import {
  type Binding,
  type MachineOrder,
  orderedRoles,
  type RoleNeed,
  withMachine,
  withMachineForAll,
} from '@helpers/machine'
import { roleLabel } from '@helpers/roles'
import { useDebouncedValue } from '@tanstack/react-pacer'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

// The machines a launch orders for the roles of its test: vCPU, RAM, the
// provider's family and the size of each disk. The roles come from the
// stand on the current inputs (`runs:roles`); a role placed on a stand's
// machines is the stand's. A package names no machine: this is where it
// is chosen.
const getStyles = (theme: GrafanaTheme2) => ({
  row: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0,1.2fr) repeat(3, minmax(0,1fr))',
    alignItems: 'start',
    gap: theme.spacing(1.5),
    '& > *': { minWidth: 0, marginBottom: 0 },
  }),
  forAll: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0,1.2fr) repeat(3, minmax(0,1fr)) auto',
    alignItems: 'start',
    gap: theme.spacing(1.5),
    '& > *': { minWidth: 0, marginBottom: 0 },
    '& > button': { marginTop: theme.spacing(3) },
  }),
  disks: css({ gridColumn: '2 / -1', display: 'flex', flexWrap: 'wrap', gap: theme.spacing(1.5) }),
})

export function MachinesEditor({
  slug,
  request,
  value,
  onChange,
  disabled,
}: {
  slug: string
  // The launch as the form holds it: what the stand reads its roles from.
  request: Schemas['PackRunInput']
  value: Binding
  onChange: (next: Binding) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  // The form gives a new object every render: the request is waited for
  // by its text, and the request of that text is asked.
  const text = JSON.stringify(request)
  const [asked] = useDebouncedValue(text, { wait: 400 })
  const [settled, setSettled] = useState(request)
  if (asked === text && JSON.stringify(settled) !== text) setSettled(request)
  const roles = useQuery({
    ...packRunQueries.roles(slug, settled),
    placeholderData: (prev) => prev,
  })
  const ordered = orderedRoles(roles.data?.roles ?? [], value)

  if (!request.test) return <Text color="secondary">{t('machines.pickTestFirst')}</Text>
  if (roles.isPending) return <LoadingPlaceholder text={t('common.misc.loading')} />
  if (roles.isError)
    return <ErrorState error={roles.error} onRetry={() => void roles.refetch()} compact />

  return (
    <Stack direction="column" gap={2}>
      <ForAll
        disabled={disabled || ordered.length === 0}
        onApply={(machine) => onChange(withMachineForAll(value, ordered, machine))}
      />
      {ordered.length === 0 ? (
        <Text color="secondary">{t('machines.noneOrdered')}</Text>
      ) : (
        ordered.map((role) => (
          <RoleMachine
            key={role.key}
            role={role}
            value={value.machines?.[role.key]}
            disabled={disabled}
            onChange={(machine) => onChange(withMachine(value, role.key, machine))}
          />
        ))
      )}
    </Stack>
  )
}

// One machine for every role at once: the usual launch.
function ForAll({
  onApply,
  disabled,
}: {
  onApply: (machine: Pick<MachineOrder, 'vcpu' | 'ram_gb' | 'platform'>) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const [vcpu, setVcpu] = useState('')
  const [ram, setRam] = useState('')
  const [platform, setPlatform] = useState('')
  const ready = Number(vcpu) > 0 && Number(ram) > 0
  return (
    <div className={styles.forAll}>
      <Text weight="medium">{t('machines.forAll')}</Text>
      <Field label={t('machines.vcpu')} disabled={disabled}>
        <Input
          type="number"
          min={1}
          value={vcpu}
          onChange={(e) => setVcpu(e.currentTarget.value)}
        />
      </Field>
      <Field label={t('machines.ram')} disabled={disabled}>
        <Input type="number" min={1} value={ram} onChange={(e) => setRam(e.currentTarget.value)} />
      </Field>
      <Field label={t('machines.platform')} disabled={disabled}>
        <Input
          value={platform}
          placeholder={t('machines.platformDefault')}
          onChange={(e) => setPlatform(e.currentTarget.value)}
        />
      </Field>
      <Button
        type="button"
        variant="secondary"
        disabled={disabled || !ready}
        onClick={() =>
          onApply({
            vcpu: Number(vcpu),
            ram_gb: Number(ram),
            ...(platform.trim() ? { platform: platform.trim() } : {}),
          })
        }
      >
        {t('machines.apply')}
      </Button>
    </div>
  )
}

// A role's machine: the numbers the launch orders and its disks' sizes; an
// empty disk takes what the workload needs.
function RoleMachine({
  role,
  value,
  onChange,
  disabled,
}: {
  role: RoleNeed
  value: MachineOrder | undefined
  onChange: (next: MachineOrder | undefined) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const machine: MachineOrder = value ?? { vcpu: 0, ram_gb: 0 }
  const set = (patch: Partial<MachineOrder>) => onChange({ ...machine, ...patch })
  const number = (text: string) => (text === '' ? 0 : Number(text))
  const missing = !value || machine.vcpu <= 0 || machine.ram_gb <= 0
  return (
    <div className={styles.row}>
      <Stack direction="column" gap={0}>
        <Text weight="medium">{roleLabel(t, role.key)}</Text>
        <Text color="secondary" variant="bodySmall">
          {[
            t('machines.count', { count: role.count }),
            role.generator ? t('machines.generator') : undefined,
          ]
            .filter(Boolean)
            .join(' · ')}
        </Text>
      </Stack>
      <Field
        label={t('machines.vcpu')}
        disabled={disabled}
        invalid={missing}
        error={missing ? t('machines.required') : undefined}
      >
        <Input
          type="number"
          min={1}
          value={machine.vcpu || ''}
          onChange={(e) => set({ vcpu: number(e.currentTarget.value) })}
        />
      </Field>
      <Field label={t('machines.ram')} disabled={disabled} invalid={missing}>
        <Input
          type="number"
          min={1}
          value={machine.ram_gb || ''}
          onChange={(e) => set({ ram_gb: number(e.currentTarget.value) })}
        />
      </Field>
      <Field label={t('machines.platform')} disabled={disabled}>
        <Input
          value={machine.platform ?? ''}
          placeholder={t('machines.platformDefault')}
          onChange={(e) => {
            const { platform: _, ...rest } = machine
            const next = e.currentTarget.value.trim()
            onChange(next ? { ...rest, platform: next } : rest)
          }}
        />
      </Field>
      {role.disks.length > 0 && (
        <div className={styles.disks}>
          {role.disks.map((disk) => (
            <Field
              key={disk.key}
              label={t('machines.disk', { disk: disk.key })}
              description={
                disk.need_gb
                  ? t('machines.diskNeed', { gb: disk.need_gb })
                  : t('machines.diskNoNeed')
              }
              disabled={disabled}
            >
              <Input
                type="number"
                min={1}
                value={machine.disks?.[disk.key] ?? ''}
                placeholder={disk.need_gb ? String(disk.need_gb) : undefined}
                onChange={(e) => {
                  const disks = { ...machine.disks }
                  const size = number(e.currentTarget.value)
                  if (size > 0) disks[disk.key] = size
                  else delete disks[disk.key]
                  const { disks: _, ...rest } = machine
                  onChange(Object.keys(disks).length > 0 ? { ...rest, disks } : rest)
                }}
              />
            </Field>
          ))}
        </div>
      )}
    </div>
  )
}
