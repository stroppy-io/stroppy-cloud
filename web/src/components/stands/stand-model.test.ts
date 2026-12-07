import type { Stand, StandMachine } from '@api/queries/stands'
import { describe, expect, it } from 'vitest'
import { calibrationText, filterStands, isLeased, machineSummary } from './stand-model'

const machine = (extra: Partial<StandMachine>): StandMachine => ({
  name: 'pg-1',
  labels: {},
  agent: true,
  ...extra,
})

// What an agent reports of an 8-vCPU, 32 GB machine.
const facts = {
  model: 'Xeon',
  vendor: 'GenuineIntel',
  sockets: 1,
  cores_per_socket: 8,
  threads_per_core: 1,
  numa_nodes: 1,
  vcpu: 8,
  ram_gb: 32,
  kernel: '6.8',
  system_vendor: 'QEMU',
  virtualized: true,
}

// A calibration as the platform records one.
const calib = (index: number, effectiveClass?: string) => ({
  version: '1',
  cpu_st: 100,
  cpu_mt: 800,
  mem_gbps: 10,
  disk_iops: 5000,
  disk_mbps: 200,
  steal: 0,
  index,
  effective_class: effectiveClass,
  measured_at: '2026-12-07T00:00:00Z',
})

describe('a machine of a stand', () => {
  it('reads as its size once the agent reported it', () => {
    expect(machineSummary(machine({}))).toBe('')
    expect(machineSummary(machine({ facts }))).toBe('8 vCPU · 32 GB')
  })

  it('shows its calibration, or a dash without one', () => {
    expect(calibrationText(machine({}))).toBe('—')
    expect(calibrationText(machine({ calib: calib(0) }))).toBe('—')
    expect(calibrationText(machine({ calib: calib(104) }))).toBe('104')
    expect(calibrationText(machine({ calib: calib(104, 'standard-v3') }))).toBe('104 · standard-v3')
  })
})

describe('the stands list', () => {
  const stand = (
    name: string,
    labels?: Record<string, string>,
    state: Stand['state'] = 'free'
  ): Stand =>
    ({
      id: name,
      name,
      labels,
      state,
      origin: 'ssh',
      machines: [],
      created_at: '2026-12-07T00:00:00Z',
    }) as Stand

  it.each([
    ['everything', undefined, 2],
    ['nothing narrowed', '  ', 2],
    ['a name', 'LAB', 1],
    ['a label', 'owner=team', 1],
    ['what is not there', 'prod', 0],
  ])('keeps %s', (_name, q, count) => {
    const stands = [stand('perf-lab', { owner: 'team-a' }), stand('scratch')]
    expect(filterStands(stands, q)).toHaveLength(count)
  })

  it('knows a leased stand', () => {
    expect(isLeased(stand('a', undefined, 'busy'))).toBe(true)
    expect(isLeased(stand('a', undefined, 'dirty'))).toBe(false)
  })
})
