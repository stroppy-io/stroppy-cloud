import type { TFunction } from 'i18next'
import { expect, it } from 'vitest'
import { providerView } from './run-provider'

const t = ((_: string, values: Record<string, unknown>) =>
  `${values.vcpu}c${values.ram}g`) as unknown as TFunction

it('shows the provider and the machines ordered for new machines, not borrowed ones', () => {
  expect(
    providerView(t, {
      pack: { test: 'demo/x@0.1.0', title: { en: 'X' }, closure_sha256: 'fixture' },
      summary: { provider_kind: 'yandex' },
      snapshot: { provider_profile: { id: 'profile', name: 'yc' } },
      pack_spec: {
        inputs: {},
        topology: {
          roles: [
            { key: 'attached', count: 1, created: 0 },
            { key: 'worker_custom', count: 3, created: 2, vcpu: 16, ram_gb: 64 },
          ],
          components: [],
          resources: [],
          links: [],
        },
      },
    })
  ).toEqual({
    primary: 'yc · yandex',
    secondary: 'worker_custom: 16c64g × 2',
    title: 'yc · yandex\nworker_custom: 16c64g × 2',
  })
})

it('a run of the old path carries no machines', () => {
  expect(
    providerView(t, {
      snapshot: { provider_profile: { id: 'profile', name: 'yc' } },
    })
  ).toEqual({ primary: 'yc', secondary: undefined, title: 'yc' })
})
