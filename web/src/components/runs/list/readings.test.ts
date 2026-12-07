import { i18n } from '@lib/i18n'
import { describe, expect, it } from 'vitest'
import { runReadings } from './readings'

const t = i18n.getFixedT('en')

describe('partial run summaries', () => {
  it.each([
    [{ errors: 3 }, ['3 errors']],
    [{ errors: 0 }, ['0 errors']],
    [{ latency_p50_ms: 2 }, ['p50 2 ms']],
    [{ qps: 0, tps: 9, errors: 1 }, ['0 qps', '1 error']],
    [{ tps: 10, latency_p99_ms: 25 }, ['10 tps', 'p99 25 ms']],
    [{}, []],
  ] as const)('does not require throughput to show %j', (headline, expected) => {
    expect(runReadings({ headline }, t).map((r) => r.text)).toEqual(expected)
  })

  it('labels a lone series sample as last, not as the run aggregate', () => {
    const series = [{ t: 1700000000000, v: 17 }]
    expect(runReadings({ qps_series: series }, t)[0]?.text).toBe('last: 17 qps')
    expect(runReadings({ qps_series: series, headline: { qps: 4 } }, t)[0]?.text).toBe('4 qps')
  })
})
