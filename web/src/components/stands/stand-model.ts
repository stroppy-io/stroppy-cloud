// The model of the stands list and of a machine: what a row shows and how
// the search narrows. Pure: the pages render it.
import type { Stand, StandMachine } from '@api/queries/stands'

// A machine as one line: its vCPU and memory as the agent reports them, or
// nothing before it reported.
export function machineSummary(machine: StandMachine): string {
  const facts = machine.facts
  if (!facts) return ''
  return `${facts.vcpu} vCPU · ${facts.ram_gb} GB`
}

// The calibration index of a machine: 100 is the reference platform; absent
// is a dash.
export function calibrationText(machine: StandMachine): string {
  const calib = machine.calib
  if (!calib || calib.index === 0) return '—'
  return calib.effective_class ? `${calib.index} · ${calib.effective_class}` : String(calib.index)
}

// The stands whose name or labels carry the query, in any letter case; an
// empty query keeps all.
export function filterStands(stands: readonly Stand[], q: string | undefined): Stand[] {
  const needle = q?.trim().toLowerCase()
  if (!needle) return [...stands]
  return stands.filter((stand) =>
    [stand.name, ...Object.entries(stand.labels ?? {}).map(([key, value]) => `${key}=${value}`)]
      .join(' ')
      .toLowerCase()
      .includes(needle)
  )
}

// Whether the stand may be deleted: a leased one is refused by the server.
export function isLeased(stand: Stand): boolean {
  return stand.state === 'busy'
}
