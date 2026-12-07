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
    expect(packRunLink(widget, run, range)).toBeUndefined())
  it('never creates a private link without the run context', () =>
    expect(packRunLink({ kind: 'logs' }, undefined, range)).toBeUndefined())
})

describe('saved files of a package run', () => {
  it('binds declared file keys to artifact ids by the name the interpreter gives them', () => {
    expect(
      packRunFiles([
        { id: 'artifact/1', name: 'file-report' },
        { id: 'artifact/2', name: 'console.log' },
        { id: 'artifact/3', name: 'file-' },
        { id: 'artifact/4', name: 'file-config.json' },
      ])
    ).toEqual(
      new Map([
        ['report', 'artifact/1'],
        ['config.json', 'artifact/4'],
      ])
    )
    expect(packRunFiles([])).toEqual(new Map())
  })
})
