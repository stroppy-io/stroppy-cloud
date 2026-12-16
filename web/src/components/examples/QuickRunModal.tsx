import { keys } from '@api/queries/keys'
import { exampleMutations, providerQueries } from '@api/queries/results'
import type { Example, TenantMembership } from '@api/types'
import { ErrorState } from '@app/ErrorState'
import { toast } from '@app/Toaster'
import { useTestSource } from '@components/presets/useTestSource'
import { Alert, Button, Field, Modal, Select, Stack, Text } from '@grafana/ui'
import { parseTestAddress } from '@helpers/test-address'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TenantField } from './TenantField'

// An example launched as it is; nothing is saved. The provider profile is
// the tenant's ready one the user picks; left out, the tenant's only ready
// one is used.
export function QuickRunModal({
  example,
  tenants,
  defaultSlug,
  onClose,
}: {
  example: Example
  tenants: TenantMembership[]
  defaultSlug?: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const title = t(`examples.items.${example.id}.title`)
  const runnable = tenants.filter((m) => m.role !== 'viewer')
  const [slug, setSlug] = useState(
    runnable.find((m) => m.tenant.slug === defaultSlug)?.tenant.slug ?? runnable[0]?.tenant.slug
  )
  const [provider, setProvider] = useState<string | undefined>()
  const providers = useQuery({ ...providerQueries.list(slug ?? ''), enabled: !!slug })
  const ready = (providers.data?.data ?? []).filter((p) => p.status === 'ready')
  // The first checked provider is chosen unless the user picks another.
  const picked = provider ?? ready[0]?.id

  const launch = useMutation({
    mutationFn: () =>
      exampleMutations.quickRun(
        slug ?? '',
        example.id,
        picked ? { provider_profile_id: picked } : {}
      ),
    onSuccess: (receipt) => {
      void qc.invalidateQueries({ queryKey: [...keys.t(slug ?? ''), 'runs'] })
      toast.success(t('examples.quickRun.launched'))
      onClose()
      void navigate({ to: '/t/$slug/runs/$id', params: { slug: slug ?? '', id: receipt.id } })
    },
  })

  // The test's words are asked for when the launch failed: a refusal the
  // package declared is said in them.
  const source = useTestSource(slug ?? '', parseTestAddress(example.test), launch.isError)

  return (
    <Modal title={t('examples.quickRun.title', { name: title })} isOpen onDismiss={onClose}>
      <Stack direction="column" gap={2}>
        <Text color="secondary">{t('examples.quickRun.hint')}</Text>
        {runnable.length === 0 ? (
          <Alert severity="warning" title={t('examples.clone.noTenant')} />
        ) : (
          <>
            <TenantField
              id="quick-run-tenant"
              tenants={runnable}
              value={slug}
              onChange={(next) => {
                setSlug(next)
                setProvider(undefined)
              }}
            />
            <Field
              label={t('examples.quickRun.provider')}
              description={
                ready.length === 1
                  ? t('examples.quickRun.onlyProvider')
                  : t('examples.quickRun.providerHint')
              }
              htmlFor="quick-run-provider"
              invalid={providers.isSuccess && ready.length === 0}
              error={
                providers.isSuccess && ready.length === 0
                  ? t('examples.quickRun.noProviders')
                  : undefined
              }
            >
              <Select<string>
                inputId="quick-run-provider"
                isClearable
                isLoading={providers.isPending}
                options={ready.map((p) => ({ label: p.name, value: p.id, description: p.kind }))}
                value={picked ?? null}
                onChange={(o) => setProvider(o?.value)}
              />
            </Field>
            {launch.isError && <ErrorState error={launch.error} texts={source.texts} compact />}
          </>
        )}
      </Stack>
      <Modal.ButtonRow>
        <Button variant="secondary" fill="outline" onClick={onClose} disabled={launch.isPending}>
          {t('common.actions.cancel')}
        </Button>
        <Button
          icon={launch.isPending ? 'spinner' : 'play'}
          onClick={() => launch.mutate()}
          disabled={launch.isPending || !slug || (providers.isSuccess && ready.length === 0)}
        >
          {t('examples.actions.quickRun')}
        </Button>
      </Modal.ButtonRow>
    </Modal>
  )
}
