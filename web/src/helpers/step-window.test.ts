import { describe, expect, it } from 'vitest'
import { packStepWindow, stepWindow, stepWindows } from './step-window'

const start = '2026-12-01T12:00:00.000Z'
const finish = '2026-12-01T12:00:02.000Z'
const from = String(Date.parse(start))
const to = String(Date.parse(finish))

describe('telemetry window of one step', () => {
  it.each([
    ['finished', 'completed', start, finish, true, { from, to }],
    ['failed attempt', 'failed', start, finish, false, { from, to }],
    ['still running', 'running', start, null, false, { from, to: 'now' }],
    ['terminal run without a step end', 'running', start, null, true, undefined],
    ['end not observed', 'failed', start, null, false, undefined],
    ['retry still running', 'running', start, '2026-11-30T00:00:00Z', false, { from, to: 'now' }],
    ['pending retry with old bounds', 'pending', start, finish, false, undefined],
    ['not started', 'pending', null, null, false, undefined],
    ['reversed bounds', 'completed', finish, start, true, undefined],
    ['same instant', 'failed', start, start, true, undefined],
    ['invalid end', 'failed', start, 'invalid', false, undefined],
  ] as const)('%s', (_name, status, started_at, finished_at, terminal, expected) => {
    expect(stepWindow({ status, started_at, finished_at }, terminal)).toEqual(expected)
  })

  it.each([
    { end: finish, terminal: true, want: { from, to } },
    { end: undefined, terminal: false, want: { from, to: 'now' } },
    { end: undefined, terminal: true, want: undefined },
  ])('uses recorded package bounds (end=$end, terminal=$terminal)', ({ end, terminal, want }) => {
    expect(packStepWindow({ started_at: start, finished_at: end }, terminal)).toEqual(want)
  })

  it('offers only real step windows, in timeline order', () => {
    expect(
      stepWindows(
        [
          { title: 'Load', status: 'completed', started_at: start, finished_at: finish },
          { title: 'Warm up', status: 'running', started_at: finish, finished_at: start },
          { title: 'Measure', status: 'pending', started_at: finish, finished_at: finish },
        ],
        false
      )
    ).toEqual([
      { title: 'Load', from, to },
      { title: 'Warm up', from: to, to: 'now' },
    ])
  })
})
