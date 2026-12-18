import type { Schemas } from '@api/types'
import type { TFunction } from 'i18next'

// A machine as a launch orders it or as its agent measured it.
export type MachineShape = { vcpu?: number; ram_gb?: number; platform?: string }

// machineShape names a machine by its vCPU and RAM ("16 vCPU · 64 GB");
// undefined when the numbers are unknown (a brought machine without facts).
export function machineShape(t: TFunction, machine: MachineShape): string | undefined {
  if (!machine.vcpu || !machine.ram_gb) return undefined
  return t('common.machineShape', {
    vcpu: machine.vcpu,
    ram: Number.parseFloat(machine.ram_gb.toFixed(1)),
  })
}

// A launch's binding: the machines it orders, the stands and endpoints.
export type Binding = Schemas['PackRunBinding']

// The machine a launch orders for a role: vCPU, RAM, the provider's family
// and the sizes of its disks.
export type MachineOrder = Schemas['PackMachineOrder']

// A role of the test's stand as the launch has to fill it.
export type RoleNeed = Schemas['PackRunRoles']['roles'][number]

// The binding with the machines replaced; no machines, no key.
function withMachines(binding: Binding, machines: Record<string, MachineOrder>): Binding {
  const { machines: _, ...rest } = binding
  return Object.keys(machines).length > 0 ? { ...rest, machines } : rest
}

// The roles the launch orders machines for: those it does not place on a
// stand's machines.
export function orderedRoles(roles: readonly RoleNeed[], binding: Binding): RoleNeed[] {
  return roles.filter((role) => !binding.stands?.[role.key])
}

// The binding with one role's machine replaced, or dropped when absent.
export function withMachine(binding: Binding, role: string, machine: MachineOrder | undefined) {
  const machines = { ...binding.machines }
  if (machine) machines[role] = machine
  else delete machines[role]
  return withMachines(binding, machines)
}

// The binding with one machine for every role it orders: vCPU, RAM and
// family replaced, each role's disk sizes kept.
export function withMachineForAll(
  binding: Binding,
  roles: readonly RoleNeed[],
  machine: Pick<MachineOrder, 'vcpu' | 'ram_gb' | 'platform'>
): Binding {
  const machines: Record<string, MachineOrder> = { ...binding.machines }
  for (const role of orderedRoles(roles, binding)) {
    const disks = machines[role.key]?.disks
    machines[role.key] = { ...machine, ...(disks ? { disks } : {}) }
  }
  return withMachines(binding, machines)
}

// The roles the launch still has to give a machine.
export function missingMachines(roles: readonly RoleNeed[], binding: Binding): string[] {
  return orderedRoles(roles, binding)
    .filter((role) => !binding.machines?.[role.key])
    .map((role) => role.key)
}
