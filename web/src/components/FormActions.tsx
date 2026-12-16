import type { IconName } from '@grafana/data'
import { Button, Modal, Stack } from '@grafana/ui'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ServerErrorAlert } from './ServerErrorAlert'

// The end of every form: the server's refusal no field owns, then the
// actions. The submit is the primary one and stands at the outer edge of the
// row: first on a page, where the row starts under the fields, last in a
// dialog or a drawer (`end`), where the row ends at the right. The quiet
// actions (`onCancel`, and `children` such as reset) stand beside it. While the form is sent
// the submit shows a spinner and keeps its width and words.
export function FormActions({
  label,
  icon = 'save',
  pending,
  error,
  end,
  destructive,
  onCancel,
  children,
}: {
  label: string
  icon?: IconName
  pending: boolean
  error?: unknown
  end?: boolean
  // The submit removes or stops something: red instead of primary.
  destructive?: boolean
  // Closes without sending: the same outline button as Grafana's dialogs.
  onCancel?: () => void
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const quiet = (
    <>
      {onCancel && (
        <Button type="button" variant="secondary" fill="outline" onClick={onCancel}>
          {t('common.actions.cancel')}
        </Button>
      )}
      {children}
    </>
  )
  const submit = (
    <Button
      type="submit"
      variant={destructive ? 'destructive' : 'primary'}
      icon={pending ? 'spinner' : icon}
      disabled={pending}
    >
      {label}
    </Button>
  )
  return (
    <Stack direction="column" gap={1}>
      <ServerErrorAlert error={error} />
      {end ? (
        <Modal.ButtonRow>
          {quiet}
          {submit}
        </Modal.ButtonRow>
      ) : (
        <Stack gap={1}>
          {submit}
          {quiet}
        </Stack>
      )}
    </Stack>
  )
}
