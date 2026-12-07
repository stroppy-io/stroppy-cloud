import { describe, expect, it } from 'vitest'
import { packLaunchSchema, packRunInput } from './pack-launch'

const address = { owner: 'stroppy', name: 'postgres-tpcc', version: '1.2.3-rc.1' }

describe('package launch', () => {
  it('pins the shown release and preserves structured and falsy inputs', () => {
    expect(
      packRunInput(address, 'tpcc', 'profile', { stock: false, tiers: [], warmup: '0s' })
    ).toEqual({
      test: 'stroppy/postgres-tpcc@1.2.3-rc.1/tpcc',
      inputs: { stock: false, tiers: [], warmup: '0s' },
      provider_profile_id: 'profile',
    })
  })

  it('uses dictionary titles and retains validation properties of launch inputs', () => {
    expect(
      packLaunchSchema(
        {
          fields: [
            { name: 'tiers', json: {} },
            { name: 'version', required: true, string: {} },
          ],
        },
        new Map([['inputs.tiers', 'Тиры']])
      )
    ).toEqual({
      fields: [
        { name: 'tiers', title: 'Тиры', json: {} },
        { name: 'version', required: true, string: {} },
      ],
    })
    expect(packLaunchSchema({ fields: [{ name: null }] }, new Map())).toBeUndefined()
  })
})
