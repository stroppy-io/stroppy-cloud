import { isApiError } from '@api/errors'
import { keys } from '@api/queries/keys'
import { type Preset, presetMutations, presetQueries } from '@api/queries/presets'
import { toast } from '@app/Toaster'
import { SpecChangesTable } from '@components/diff/SpecChangesTable'
import {
  Alert,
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
import { parseDocument } from '@helpers/yaml'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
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
  const [text, setText] = useState('')
  const [parseError, setParseError] = useState<string>()
  const importPreset = useMutation({
    mutationFn: (body: z.infer<typeof document>) => presetMutations.importDocument(slug, body),
    onSuccess: async (created) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      toast.success(t('presets.import.done', { name: created.name }))
      onClose()
      void navigate({ to: '/t/$slug/presets/$id', params: { slug, id: created.id } })
    },
  })

  const submit = () => {
    setParseError(undefined)
    const parsed = document.safeParse(parseDocument(text))
    if (!parsed.success) {
      setParseError(
        t('presets.import.parseError', { detail: parsed.error.issues[0]?.message ?? '' })
      )
      return
    }
    importPreset.mutate(parsed.data)
  }

  return (
    <Modal title={t('presets.import.title')} isOpen onDismiss={onClose}>
      <Stack direction="column" gap={1}>
        <Text color="secondary">{t('presets.import.hint')}</Text>
        <FileDropzone
          options={{
            multiple: false,
            accept: { 'application/json': ['.json'], 'application/yaml': ['.yaml', '.yml'] },
          }}
          readAs="readAsText"
          onLoad={(result) => {
            if (typeof result === 'string') setText(result)
          }}
          fileListRenderer={() => null}
        >
          <FileDropzoneDefaultChildren
            primaryText={t('library.import.drop')}
            secondaryText={t('library.import.dropHint')}
          />
        </FileDropzone>
        <Field
          label={t('library.import.paste')}
          invalid={!!parseError}
          error={parseError}
          htmlFor="preset-import"
        >
          <TextArea
            id="preset-import"
            rows={10}
            value={text}
            placeholder={EXAMPLE}
            onChange={(e) => setText(e.currentTarget.value)}
          />
        </Field>
        {importPreset.isError && (
          <Alert severity="error" title={t('presets.import.failed')}>
            {isApiError(importPreset.error)
              ? importPreset.error.detail
              : String(importPreset.error)}
          </Alert>
        )}
      </Stack>
      <Modal.ButtonRow
        leftItems={
          <Button variant="secondary" fill="text" size="sm" onClick={() => setText(EXAMPLE)}>
            {t('library.import.useExample')}
          </Button>
        }
      >
        <Button variant="secondary" onClick={onClose}>
          {t('common.actions.cancel')}
        </Button>
        <Button icon="import" onClick={submit} disabled={importPreset.isPending || !text.trim()}>
          {t('common.actions.import')}
        </Button>
      </Modal.ButtonRow>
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
      <Stack direction="column" gap={2}>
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
        {diff.isError && (
          <Alert severity="error" title={t('common.errors.generic')}>
            {isApiError(diff.error) ? diff.error.detail : String(diff.error)}
          </Alert>
        )}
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
