import type { TenantMembership } from '@api/types'
import { Field, Select } from '@grafana/ui'
import { useTranslation } from 'react-i18next'

// The tenant an example is saved to or run in: one of the user's own.
export function TenantField({
  tenants,
  value,
  onChange,
  id,
}: {
  tenants: TenantMembership[]
  value: string | undefined
  onChange: (slug: string) => void
  id: string
}) {
  const { t } = useTranslation()
  return (
    <Field label={t('examples.target.tenant')} htmlFor={id}>
      <Select<string>
        inputId={id}
        options={tenants.map((m) => ({
          label: m.tenant.name,
          value: m.tenant.slug,
          description: `/t/${m.tenant.slug} · ${t(`common.role.${m.role}`)}`,
        }))}
        value={value}
        onChange={(o) => {
          if (o.value) onChange(o.value)
        }}
      />
    </Field>
  )
}
