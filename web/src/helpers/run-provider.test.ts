import { expect, it } from 'vitest'
import { providerView } from './run-provider'

it('shows the provider and the sizes requested for new machines, not borrowed ones', () => {
  expect(
    providerView({
      pack: { test: 'demo/x@0.1.0/x', closure_sha256: 'fixture' },
      summary: { provider_kind: 'yandex' },
      snapshot: { provider_profile: { id: 'profile', name: 'yc' } },
      pack_spec: {
        inputs: {},
        topology: {
          roles: [
            { key: 'attached', size: 's', count: 1, created: 0 },
            { key: 'worker_custom', size: 'l', count: 3, created: 2 },
          ],
          services: [],
          resources: [],
          links: [],
        },
      },
    })
  ).toEqual({
    primary: 'yc · yandex',
    secondary: 'worker_custom:L × 2',
    title: 'yc · yandex\nworker_custom:L × 2',
  })
})

it('a run of the old path carries no sizes any more', () => {
  expect(
    providerView({
      snapshot: { provider_profile: { id: 'profile', name: 'yc' } },
    })
  ).toEqual({ primary: 'yc', secondary: undefined, title: 'yc' })
})
