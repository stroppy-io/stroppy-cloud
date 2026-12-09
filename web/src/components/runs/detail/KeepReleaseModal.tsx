import { ConfirmModal } from '@grafana/ui'
import { useTranslation } from 'react-i18next'

export function KeepReleaseModal({
  name,
  pending,
  onClose,
  onConfirm,
}: {
  name: string
  pending: boolean
  onClose: () => void
  onConfirm: () => void
}) {
  const { t } = useTranslation()
  return (
    <ConfirmModal
      isOpen
      title={t('runs.keep.releaseTitle', { name })}
      body={t('runs.keep.releaseBody')}
      confirmText={t('runs.keep.release')}
      confirmButtonVariant="destructive"
      dismissText={t('common.actions.back')}
      disabled={pending}
      onConfirm={onConfirm}
      onDismiss={onClose}
    />
  )
}
