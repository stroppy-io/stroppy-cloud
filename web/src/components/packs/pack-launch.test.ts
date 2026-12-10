import { describe, expect, it } from 'vitest'
import { packLaunchSchema, packLaunchValues, packRunInput, testTexts } from './pack-launch'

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

  it('names a choice value in the package words when it wrote one, and keeps the value otherwise', () => {
    const schema = packLaunchSchema(
      {
        fields: [
          {
            name: 'replication',
            choice: {
              options: [
                { value: { stringValue: 'async' } },
                { value: { stringValue: 'semi_sync' } },
                { value: { boolValue: true } },
              ],
            },
          },
        ],
      },
      new Map([
        ['inputs.replication.semi_sync', 'Полусинхронная'],
        ['inputs.replication.true', 'Включено'],
      ])
    )
    const options = schema?.fields[0].choice?.options ?? []

    expect(options.map((option) => option.label)).toEqual([undefined, 'Полусинхронная', 'Включено'])
    expect(options[1].value).toEqual({ stringValue: 'semi_sync' })
  })

  it('puts the package words on every field, nested ones and sections included', () => {
    const texts = new Map([
      ['inputs.tiers', 'Тиры'],
      ['inputs.segments', 'Сегменты'],
      ['inputs.segments.vus', 'Виртуальные пользователи'],
      ['hints.segments.vus', 'Сколько сессий держит нагрузка'],
      ['inputs.mode.power', 'Мощность'],
      ['inputs.mode.streams', 'Потоки'],
      ['groups.load', 'Нагрузка'],
    ])
    const schema = packLaunchSchema(
      {
        fields: [
          { name: 'tiers', json: {} },
          { name: 'version', required: true, string: {} },
          {
            name: 'segments',
            group: 'load',
            list: {
              items: [
                { name: 'segment', object: { schema: { fields: [{ name: 'vus', int64: {} }] } } },
              ],
            },
          },
          {
            name: 'mode',
            oneOf: {
              discriminator: 'kind',
              variants: { power: { fields: [{ name: 'streams', int64: {} }] }, throughput: {} },
            },
          },
        ],
      },
      texts
    )
    const [tiers, version, segments, mode] = schema?.fields ?? []
    expect(tiers?.title).toBe('Тиры')
    expect(version).toMatchObject({ name: 'version', required: true })
    expect(segments?.title).toBe('Сегменты')
    expect(segments?.group).toBe('Нагрузка')
    expect(segments?.list?.items?.[0]?.object?.schema?.fields[0]).toMatchObject({
      title: 'Виртуальные пользователи',
      description: 'Сколько сессий держит нагрузка',
    })
    expect(mode?.oneOf?.variants.power).toMatchObject({
      title: 'Мощность',
      fields: [{ name: 'streams', title: 'Потоки' }],
    })
    expect(mode?.oneOf?.variants.throughput).toMatchObject({ title: 'throughput', fields: [] })
    expect(packLaunchSchema({ fields: [{ name: null }] }, new Map())).toBeUndefined()
  })

  it('starts the form from the defaults a schema cannot carry', () => {
    expect(
      packLaunchValues([
        { key: 'segments', kind: 'list', default: [{ vus: 16 }] },
        { key: 'mode', kind: 'oneof', default: { kind: 'power' } },
        { key: 'vus', kind: 'int', default: 8 },
        { key: 'labels', kind: 'map' },
      ])
    ).toEqual({ segments: [{ vus: 16 }], mode: { kind: 'power' } })
  })

  it("names a test's inputs by the package that declared them", () => {
    const texts = new Map([
      ['inputs.version', 'PostgreSQL version'],
      ['tests.tpcc_mysql', 'TPC-C on MySQL'],
      ['tpcc_mysql/inputs.version', 'Server version'],
      ['tpcc_mysql/hints.version', '8.0 to 8.4'],
      ['tpcc/inputs.version', 'PostgreSQL version'],
    ])
    expect(testTexts(texts, 'tpcc_mysql').get('inputs.version')).toBe('Server version')
    // Whichever order the words arrive in, the test's own win.
    const reversed = new Map([...texts].reverse())
    expect(testTexts(reversed, 'tpcc_mysql').get('inputs.version')).toBe('Server version')
    expect(testTexts(reversed, 'tpcc').get('inputs.version')).toBe('PostgreSQL version')
    expect(testTexts(texts, 'tpcc_mysql').get('hints.version')).toBe('8.0 to 8.4')
    expect(testTexts(texts, 'tpcc_mysql').get('tests.tpcc_mysql')).toBe('TPC-C on MySQL')
    expect(testTexts(texts, 'tpcc_mysql').has('tpcc/inputs.version')).toBe(false)
    expect(testTexts(texts, 'tpcc').get('inputs.version')).toBe('PostgreSQL version')
  })
})
