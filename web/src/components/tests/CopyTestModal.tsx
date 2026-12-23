import { keys } from '@api/queries/keys'
import { packQueries, publishPack } from '@api/queries/packs'
import { ErrorState } from '@app/ErrorState'
import { checkText } from '@components/packs/ide/checks'
import { Alert, Button, Field, Input, Modal, Stack } from '@grafana/ui'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { copiedFiles, TEST_NAME } from './copy-test'

// A test copied into the tenant's own area under a name the user gives, and
// opened in the editor to be changed.
export function CopyTestModal({
  slug,
  source,
  onClose,
}: {
  slug: string
  source: { owner: string; name: string; version: string }
  onClose: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const navigate = useNavigate()
  const [name, setName] = useState(source.owner === slug ? `${source.name}-copy` : source.name)
  const valid = TEST_NAME.test(name)
  const copy = useMutation({
    mutationFn: async () => {
      const { files } = await client.fetchQuery(
        packQueries.files(slug, source.owner, source.name, source.version)
      )
      const address = `${slug}/${name}`
      return publishPack(slug, { name: address, files: await copiedFiles(files, address) })
    },
    onSuccess: async (result) => {
      if (!result.ok) return
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/tests/edit', params: { slug }, search: { owner: slug, name } })
    },
  })
  const refused = copy.data && !copy.data.ok ? copy.data : undefined
  const problems = [
    ...(refused?.diagnostics.map((one) => checkText(t, one.code, one.params, one.message)) ?? []),
    ...(refused?.tests.filter((one) => !one.ok).map((one) => `${one.name}: ${one.error}`) ?? []),
    ...(refused?.error ? [refused.error] : []),
  ]
  return (
    <Modal title={t('tests.copy.title')} isOpen onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (valid && !copy.isPending) copy.mutate()
        }}
      >
        <Stack direction="column" gap={2}>
          <Field
            label={t('tests.copy.name')}
            description={t('tests.copy.hint')}
            htmlFor="copy-test-name"
            invalid={!!name && !valid}
            error={t('tests.copy.invalid')}
            noMargin
          >
            <Input
              id="copy-test-name"
              prefix={`${slug}/`}
              value={name}
              autoFocus
              onChange={(e) => {
                setName(e.currentTarget.value)
                copy.reset()
              }}
            />
          </Field>
          {copy.isError && <ErrorState error={copy.error} compact />}
          {problems.length > 0 && (
            <Alert severity="error" title={t('tests.copy.refused')} bottomSpacing={0}>
              {problems.join('. ')}
            </Alert>
          )}
        </Stack>
        <Modal.ButtonRow>
          <Button variant="secondary" fill="outline" onClick={onClose} disabled={copy.isPending}>
            {t('common.actions.cancel')}
          </Button>
          <Button
            type="submit"
            icon={copy.isPending ? 'spinner' : 'copy'}
            disabled={!valid || copy.isPending}
          >
            {t('tests.copy.action')}
          </Button>
        </Modal.ButtonRow>
      </form>
    </Modal>
  )
}
