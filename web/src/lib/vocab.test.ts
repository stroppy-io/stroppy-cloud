import {
  archiveLevelValues,
  archiveSignalValues,
  auditActionValues,
  auditTargetKindValues,
  connectivityOutcomeValues,
  errorReasonValues,
  exampleIdValues,
  exampleUseValues,
  leakReasonValues,
  metricKindValues,
  metricOriginValues,
  packCheckCodeValues,
  packPlatformFailureValues,
  packPlatformRefusalValues,
  queuePauseReasonValues,
  quotaNameValues,
  quotaUnitValues,
  runEventKindValues,
  runWaitReasonValues,
  shareTargetKindValues,
  standOpKindValues,
  standOriginValues,
  standStateValues,
  triggerValues,
} from '@api/enums'
import { eventKey } from '@components/runs/events/eventTitle'
import { describe, expect, it } from 'vitest'
import { i18n } from './i18n'

// Every value of every vocabulary the server sends (the contract's enums) has its text in both
// languages. Log levels are shown as they are: they are names, not words.
const key = (s: string) => s.replace(/[.-]/g, '_')

const vocabularies: Record<string, string[]> = {
  ArchiveLevel: archiveLevelValues.map((l) => `admin.status.archive.level.${l}`),
  ArchiveSignal: archiveSignalValues.map((s) => `admin.status.archive.signal.${s}`),
  LeakReason: leakReasonValues.map((r) => `dashboard.leaks.reason.${r}`),
  ShareTargetKind: shareTargetKindValues.flatMap((kind) => [
    `results.shares.kind.${kind}`,
    `public.kind.${kind}`,
  ]),
  StandState: standStateValues.map((s) => `stands.state.${s}`),
  StandOrigin: standOriginValues.map((o) => `stands.origin.${o}`),
  StandOpKind: standOpKindValues.map((k) => `stands.opKind.${k}`),
  ExampleId: exampleIdValues.map((id) => `examples.items.${id}.title`),
  ExampleUse: exampleUseValues.map((u) => `examples.uses.${u}`),
  RunEventKind: runEventKindValues.map((k) => `runs.events.titles.${eventKey(k)}`),
  QueuePauseReason: queuePauseReasonValues.map((r) => `settings.queue.reason.${r}`),
  RunWaitReason: runWaitReasonValues.map((r) => `runs.queue.${r}`),
  Trigger: triggerValues.map((k) => `common.trigger.${k}`),
  AuditAction: auditActionValues.map((a) => `settings.audit.actions.${a.replaceAll('.', '_')}`),
  AuditTargetKind: auditTargetKindValues.map((k) => `settings.audit.targetKinds.${k}`),
  QuotaName: quotaNameValues.map((q) => `common.quota.${key(q)}`),
  QuotaUnit: quotaUnitValues.map((u) => `common.quotaUnit.${key(u)}`),
  ErrorReason: errorReasonValues.map((r) => `common.errors.reasons.${r}`),
  PackCheckCode: packCheckCodeValues.map((c) => `packs.checks.${c}`),
  PackPlatformFailure: packPlatformFailureValues.map((k) => `runs.pack.platformFailure.${k}`),
  PackPlatformRefusal: packPlatformRefusalValues.map((k) => `common.errors.refusals.${k}`),
  // Why a logs query stayed unchecked (check.UncheckedParam values).
  UncheckedLogsQuery: ['victorialogs_unreachable', 'no_victorialogs'].map(
    (c) => `packs.checks.unchecked.${c}`
  ),
  MetricOrigin: metricOriginValues.map((o) => `runs.metrics.origin.${o}`),
  MetricKind: metricKindValues.map((k) => `runs.metrics.kind.${k}`),
  ConnectivityOutcome: connectivityOutcomeValues.map(
    (o) => `runs.overview.connectivity.outcomes.${o}`
  ),
}

describe('vocabularies', () => {
  for (const lng of ['ru', 'en'])
    for (const [name, keys] of Object.entries(vocabularies))
      it(`${name} reads in ${lng}`, () => {
        const missing = keys.filter((k) => !i18n.exists(k, { lng }))
        expect(missing).toEqual([])
      })
})
