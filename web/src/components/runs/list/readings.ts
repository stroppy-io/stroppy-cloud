import type { Run } from '@api/types'
import { formatMetric } from '@helpers/format'
import type { TFunction } from 'i18next'

interface Reading {
  text: string
  alarm?: boolean
}

// First available reading stays visible even at compact density. A sample
// from the series is not the aggregate reported for the whole run.
export function runReadings(summary: Run['summary'], t: TFunction): Reading[] {
  const values = summary?.headline
  const readings: Reading[] = []
  const rate = values?.qps ?? values?.tps
  if (rate !== undefined) {
    readings.push({ text: formatMetric(rate, values?.qps !== undefined ? 'qps' : 'tps') })
  } else {
    const sample = summary?.qps_series?.at(-1)
    if (sample)
      readings.push({ text: `${t('runs.metrics.last')}: ${formatMetric(sample.v, 'qps')}` })
  }
  for (const quantile of ['p99', 'p50']) {
    const ms = values?.[`latency_${quantile}_ms`]
    if (ms !== undefined) readings.push({ text: `${quantile} ${formatMetric(ms, 'ms')}` })
  }
  if (values?.errors !== undefined) {
    readings.push({
      text: t('runs.list.errors', { count: values.errors }),
      alarm: values.errors > 0,
    })
  }
  return readings
}
