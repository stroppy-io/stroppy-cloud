import {
  auditActionValues,
  auditTargetKindValues,
  commitDurabilityValues,
  connectivityOutcomeValues,
  errorReasonValues,
  exampleIdValues,
  exampleUseValues,
  metricGroupValues,
  metricKeyValues,
  metricKindValues,
  metricOriginValues,
  packCheckCodeValues,
  packPlatformFailureValues,
  quotaNameValues,
  quotaUnitValues,
  requirementReasonValues,
  runEventKindValues,
  runStageKindValues,
  runWaitReasonValues,
  shareTargetKindValues,
  standOpKindValues,
  standOriginValues,
  standStateValues,
  topologyModeValues,
  topologyRoleValues,
  triggerValues,
  tuningModeValues,
} from '@api/enums'
import { eventKey } from '@components/runs/events/eventTitle'
import { describe, expect, it } from 'vitest'
import { i18n } from './i18n'

// Every value of every vocabulary the server sends (the contract's enums) has its text in both
// languages. Log levels and database kinds are shown as they are: they are names, not words.
const key = (s: string) => s.replace(/[.-]/g, '_')

// Database groups read as the product's name in any language.
const productGroups = new Set(['PostgreSQL', 'MySQL', 'CockroachDB', 'Picodata'])

const vocabularies: Record<string, string[]> = {
  ShareTargetKind: shareTargetKindValues.flatMap((kind) => [
    `results.shares.kind.${kind}`,
    `public.kind.${kind}`,
  ]),
  StandState: standStateValues.map((s) => `stands.state.${s}`),
  StandOrigin: standOriginValues.map((o) => `stands.origin.${o}`),
  StandOpKind: standOpKindValues.map((k) => `stands.opKind.${k}`),
  ExampleId: exampleIdValues.map((id) => `examples.items.${id}.title`),
  ExampleUse: exampleUseValues.map((u) => `examples.uses.${u}`),
  TopologyRole: topologyRoleValues.map((r) => `common.topologyRole.${r}`),
  TopologyMode: topologyModeValues.map((m) => `common.topologyMode.${m}`),
  RequirementReason: requirementReasonValues.map((r) => `library.requirements.reasons.${r}`),
  RunEventKind: runEventKindValues.map((k) => `runs.events.titles.${eventKey(k)}`),
  RunWaitReason: runWaitReasonValues.map((r) => `runs.queue.${r}`),
  RunStageKind: runStageKindValues.map((k) => `runs.stage.${k}`),
  Trigger: triggerValues.map((k) => `common.trigger.${k}`),
  AuditAction: auditActionValues.map((a) => `settings.audit.actions.${a.replaceAll('.', '_')}`),
  AuditTargetKind: auditTargetKindValues.map((k) => `settings.audit.targetKinds.${k}`),
  MetricKey: metricKeyValues.map((m) => `catalog.metrics.${m}.title`),
  MetricGroup: metricGroupValues
    .filter((g) => !productGroups.has(g))
    .map((g) => `runs.metrics.groups.${g.toLowerCase()}`),
  QuotaName: quotaNameValues.map((q) => `common.quota.${key(q)}`),
  QuotaUnit: quotaUnitValues.map((u) => `common.quotaUnit.${key(u)}`),
  ErrorReason: errorReasonValues.map((r) => `common.errors.reasons.${r}`),
  PackCheckCode: packCheckCodeValues.map((c) => `packs.checks.${c}`),
  PackPlatformFailure: packPlatformFailureValues.map((k) => `runs.pack.platformFailure.${k}`),
  // Why a logs query stayed unchecked (check.UncheckedParam values).
  UncheckedLogsQuery: ['victorialogs_unreachable', 'no_victorialogs'].map(
    (c) => `packs.checks.unchecked.${c}`
  ),
  MetricOrigin: metricOriginValues.map((o) => `runs.metrics.origin.${o}`),
  MetricKind: metricKindValues.map((k) => `runs.metrics.kind.${k}`),
  TuningMode: tuningModeValues.map((m) => `runs.overview.tuning.modes.${m}`),
  CommitDurability: commitDurabilityValues.map((d) => `runs.overview.tuning.durabilities.${d}`),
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
