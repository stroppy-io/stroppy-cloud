import { keys } from '@api/queries/keys'
import { type Preset, presetMutations, presetQueries } from '@api/queries/presets'
import { ErrorState } from '@app/ErrorState'
import { toast } from '@app/Toaster'
import { SpecChangesTable } from '@components/diff/SpecChangesTable'
import { FormActions } from '@components/FormActions'
import { ContentSkeleton } from '@components/Skeleton'
import {
  Box,
  Button,
  Combobox,
  Field,
  FileDropzone,
  FileDropzoneDefaultChildren,
  Modal,
  Stack,
  Text,
  TextArea,
} from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { parseDocument } from '@helpers/yaml'
import { useForm } from '@tanstack/react-form'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

// A pasted or dropped document is read before it is sent: the kind is the
// preset's and the spec is there.
const document = z.object({
  api_version: z.string().default('stroppy.io/v1'),
  kind: z.literal('Preset'),
  metadata: z.object({ name: z.string(), description: z.string().optional() }).optional(),
  spec: z.record(z.string(), z.json()),
})

const EXAMPLE = `api_version: stroppy.io/v1
kind: Preset
metadata:
  name: nightly tpc-c
spec:
  test: stroppy/postgres-tpcc@v0/tpcc
  inputs: { warehouses: 100 }
  provider_profile: yc`

// A preset from a document pasted or dropped in; the new preset opens next.
// An input the test's form marks secret is not in a document: give it in the
// form that follows.
export function PresetImportModal({ slug, onClose }: { slug: string; onClose: () => void }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const client = useQueryClient()
  const schema = useMemo(
    () =>
      z.object({
        text: z
          .string()
          .trim()
          .min(1, t('presets.import.empty'))
          .superRefine((text, ctx) => {
            const parsed = document.safeParse(parseDocument(text))
            if (!parsed.success)
              ctx.addIssue({
                code: 'custom',
                message: t('presets.import.parseError', {
                  detail: parsed.error.issues[0]?.message ?? '',
                }),
              })
          }),
      }),
    [t]
  )
  const form = useForm({
    defaultValues: { text: '' },
    validators: { onDynamic: schema },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      const parsed = document.safeParse(parseDocument(value.text))
      if (!parsed.success) return
      try {
        const created = await presetMutations.importDocument(slug, parsed.data)
        await client.invalidateQueries({ queryKey: keys.t(slug) })
        toast.success(t('presets.import.done', { name: created.name }))
        onClose()
        void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: created.id } })
      } catch (e) {
        applyServerErrors(formApi, e, t('presets.import.failed'))
      }
    },
  })

  return (
    <Modal title={t('presets.import.title')} isOpen onDismiss={onClose}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <Box marginBottom={2}>
          <Text color="secondary">{t('presets.import.hint')}</Text>
        </Box>
        <form.Field name="text">
          {(field) => (
            <>
              <Box marginBottom={2}>
                <FileDropzone
                  options={{
                    multiple: false,
                    accept: {
                      'application/json': ['.json'],
                      'application/yaml': ['.yaml', '.yml'],
                    },
                  }}
                  readAs="readAsText"
                  onLoad={(result) => {
                    if (typeof result === 'string') field.handleChange(result)
                  }}
                  fileListRenderer={() => null}
                >
                  <FileDropzoneDefaultChildren
                    primaryText={t('library.import.drop')}
                    secondaryText={t('library.import.dropHint')}
                  />
                </FileDropzone>
              </Box>
              <Field
                label={t('library.import.paste')}
                description={
                  <Button
                    variant="secondary"
                    fill="text"
                    size="sm"
                    onClick={() => field.handleChange(EXAMPLE)}
                  >
                    {t('library.import.useExample')}
                  </Button>
                }
                htmlFor={field.name}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
              >
                <TextArea
                  id={field.name}
                  rows={10}
                  value={field.state.value}
                  placeholder={EXAMPLE}
                  onBlur={field.handleBlur}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            </>
          )}
        </form.Field>
        <form.Subscribe selector={(s) => [s.isSubmitting, s.errorMap.onServer] as const}>
          {([pending, error]) => (
            <FormActions
              end
              label={t('common.actions.import')}
              icon="import"
              pending={pending}
              error={error}
              onCancel={onClose}
            />
          )}
        </form.Subscribe>
      </form>
    </Modal>
  )
}

// What differs between a preset and another, field by field, as their
// documents read.
export function PresetDiffModal({
  slug,
  preset,
  onClose,
}: {
  slug: string
  preset: Preset
  onClose: () => void
}) {
  const { t } = useTranslation()
  const presets = useQuery(presetQueries.list(slug, undefined))
  const others = (presets.data?.items ?? []).filter((item) => item.id !== preset.id)
  const [against, setAgainst] = useState<string>()
  const diff = useQuery({
    ...presetQueries.diff(slug, preset.id, against ?? ''),
    enabled: !!against,
  })
  const other = others.find((item) => item.id === against)

  return (
    <Modal title={t('presets.diff.title', { name: preset.name })} isOpen onDismiss={onClose}>
      <Stack direction="column" gap={0}>
        <Field label={t('presets.diff.against')} required>
          <Combobox
            value={against ?? null}
            isClearable
            options={others.map((item) => ({
              value: item.id,
              label: item.name,
              description: item.test,
            }))}
            loading={presets.isPending}
            onChange={(option) => setAgainst(option?.value)}
          />
        </Field>
        {diff.isFetching && !diff.data && <ContentSkeleton />}
        {diff.isError && <ErrorState error={diff.error} compact />}
        {diff.data && (
          <SpecChangesTable
            changes={diff.data.changes}
            aLabel={preset.name}
            bLabel={other?.name ?? against ?? ''}
          />
        )}
      </Stack>
      <Modal.ButtonRow>
        <Button variant="secondary" onClick={onClose}>
          {t('common.actions.close')}
        </Button>
      </Modal.ButtonRow>
    </Modal>
  )
}
