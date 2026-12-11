import { dateTime } from '@grafana/data'
import { describe, expect, it } from 'vitest'
import { packRunFiles, packRunLink } from './run-links'

const from = dateTime('2026-12-01T00:00:00Z'),
  to = dateTime('2026-12-01T00:01:00Z')
const range = { from, to, raw: { from, to: 'now' } }
const run = { slug: 'alpha', id: 'r1', files: new Map([['report', 'opaque/id']]) }

describe('package navigation widgets', () => {
  it('carries LogsQL as data and preserves the live end of the window', () => {
    const expr = 'level:error | stats count() by ("service")'
    expect(packRunLink({ kind: 'logs', params: { query: expr } }, run, range)).toEqual({
      to: '/t/$slug/runs/$id/logs',
      params: { slug: 'alpha', id: 'r1' },
      search: { from: String(from.valueOf()), to: 'now', logsQL: expr },
    })
  })
  it('opens normal logs without a raw query', () => {
    expect(packRunLink({ kind: 'logs' }, run, range)?.search).toEqual({
      from: String(from.valueOf()),
      to: 'now',
    })
  })
  it('looks up the file key in the run result, never in an URL supplied by the package', () => {
    expect(
      packRunLink(
        { kind: 'file_link', params: { file: 'report', href: 'https://invalid.example/' } },
        run,
        range
      )
    ).toEqual({
      to: '/t/$slug/runs/$id/artifacts',
      params: { slug: 'alpha', id: 'r1' },
      search: { artifact: 'opaque/id' },
    })
  })
  it.each([
    { kind: 'file_link', params: { file: 'missing' } },
    { kind: 'file_link' },
    { kind: 'chart' },
  ])('does not invent a destination: %j', (widget) =>
    expect(packRunLink(widget, run, range)).toBeUndefined()
  )
  it('never creates a private link without the run context', () =>
    expect(packRunLink({ kind: 'logs' }, undefined, range)).toBeUndefined())
})

describe('saved files of a package run', () => {
  it('binds declared file keys to the artifacts the interpreter names after the run', () => {
    const id = '9f3c1a7e-5b2d-4e6f-8a0b-1c2d3e4f5a6b'
    expect(
      packRunFiles(id, [
        { id: 'artifact/1', name: `${id}-file-report` },
        { id: 'artifact/2', name: 'console.log' },
        { id: 'artifact/3', name: `${id}-file-` },
        { id: 'artifact/4', name: `${id}-file-config.json` },
      ])
    ).toEqual(
      new Map([
        ['report', 'artifact/1'],
        ['config.json', 'artifact/4'],
      ])
    )
    expect(packRunFiles(id, [])).toEqual(new Map())
  })
  // Graphene knows a record by its name alone: a record of another run is
  // never taken for this one's.
  it("ignores a file whose record is another run's", () => {
    expect(
      packRunFiles('run-1', [
        { id: 'artifact/1', name: 'run-2-file-report' },
        { id: 'artifact/2', name: 'file-report' },
      ])
    ).toEqual(new Map())
  })
  it('takes the last run of a step for a file the step saved several times', () => {
    expect(
      packRunFiles('run-1', [
        { id: 'artifact/1', name: 'run-1-file-report-vus8' },
        { id: 'artifact/2', name: 'run-1-file-report-vus16' },
      ])
    ).toEqual(new Map([['report', 'artifact/2']]))
  })
})
