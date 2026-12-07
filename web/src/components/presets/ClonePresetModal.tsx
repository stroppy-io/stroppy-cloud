import { type Preset, presetMutations } from '@api/queries/presets'
import { toast } from '@app/Toaster'
import { Button, Field, Input, Modal } from '@grafana/ui'
import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

// A copy of a preset under a new name: the same test, inputs and binding.
export function ClonePresetModal({
  slug,
  preset,
  onClose,
  onCloned,
}: {
  slug: string
  preset: Preset
  onClose: () => void
  onCloned: (copy: Preset) => void
}) {
  const { t } = useTranslation()
  const [name, setName] = useState(`${preset.name} — ${t('presets.copySuffix')}`)
  const clone = useMutation({
    mutationFn: () => presetMutations.clone(slug, preset.id, name.trim()),
    onSuccess: (copy) => {
      toast.success(t('presets.cloned', { name: copy.name }))
      onCloned(copy)
    },
    onError: (e) => toast.error(e),
  })

  return (
    <Modal title={t('presets.cloneTitle', { name: preset.name })} isOpen onDismiss={onClose}>
      <Field label={t('presets.form.name')} htmlFor="clone-name" required>
        <Input
          id="clone-name"
          value={name}
          autoFocus
          onChange={(e) => setName(e.currentTarget.value)}
        />
      </Field>
      <Modal.ButtonRow>
        <Button variant="secondary" onClick={onClose}>
          {t('common.actions.cancel')}
        </Button>
        <Button
          icon="copy"
          disabled={!name.trim() || clone.isPending}
          onClick={() => clone.mutate()}
        >
          {t('presets.clone')}
        </Button>
      </Modal.ButtonRow>
    </Modal>
  )
}
