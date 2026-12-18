import type { TFunction } from 'i18next'
import { expect, it } from 'vitest'
import {
  machineShape,
  missingMachines,
  orderedRoles,
  type RoleNeed,
  withMachine,
  withMachineForAll,
} from './machine'

const t = ((key: string, values: Record<string, unknown>) =>
  `${key}:${values.vcpu}/${values.ram}`) as unknown as TFunction

it('names a machine by its vCPU and RAM', () => {
  expect(machineShape(t, { vcpu: 16, ram_gb: 64 })).toBe('common.machineShape:16/64')
  expect(machineShape(t, { vcpu: 8, ram_gb: 62.849 })).toBe('common.machineShape:8/62.8')
})

it('names nothing it does not know', () => {
  expect(machineShape(t, {})).toBeUndefined()
  expect(machineShape(t, { vcpu: 8 })).toBeUndefined()
})

const roles: RoleNeed[] = [
  { key: 'db', count: 3, generator: false, disks: [{ key: 'data', need_gb: 100 }] },
  { key: 'proxy', count: 1, generator: false, disks: [] },
  { key: 'runner', count: 1, generator: true, disks: [] },
]

it('orders machines only for roles no stand takes', () => {
  const onStand = { stands: { proxy: { stand: 'lab' } } }
  expect(orderedRoles(roles, onStand).map((role) => role.key)).toEqual(['db', 'runner'])
  expect(missingMachines(roles, onStand)).toEqual(['db', 'runner'])
})

it('gives every ordered role one machine and keeps the disks each was given', () => {
  const sized = withMachine({}, 'db', { vcpu: 4, ram_gb: 16, disks: { data: 500 } })
  const all = withMachineForAll({ ...sized, stands: { proxy: { stand: 'lab' } } }, roles, {
    vcpu: 16,
    ram_gb: 64,
    platform: 'highfreq-v3',
  })
  expect(all.machines).toEqual({
    db: { vcpu: 16, ram_gb: 64, platform: 'highfreq-v3', disks: { data: 500 } },
    runner: { vcpu: 16, ram_gb: 64, platform: 'highfreq-v3' },
  })
  expect(missingMachines(roles, all)).toEqual([])
  expect(withMachine(all, 'db', undefined).machines).toEqual({ runner: all.machines?.runner })
})
