import { Button } from '@grafana/ui'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

export function CompareSelectionButton({ slug, ids }: { slug: string; ids: string[] }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  return (
    <Button
      size="sm"
      variant="secondary"
      icon="columns"
      disabled={ids.length < 2 || ids.length > 16}
      tooltip={ids.length < 2 ? t('runs.selected.compareHint') : undefined}
      onClick={() =>
        void navigate({ to: '/t/$slug/compare', params: { slug }, search: { runs: ids } })
      }
    >
      {t('runs.selected.compare', { count: ids.length })}
    </Button>
  )
}
