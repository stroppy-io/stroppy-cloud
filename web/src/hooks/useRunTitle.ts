import { runTitle, type TitledRun } from '@helpers/run-title'
import { useCallback } from 'react'
import { useTranslation } from 'react-i18next'

// Names runs in the reader's language.
export function useRunTitle(): (run: TitledRun) => string {
  const { t, i18n } = useTranslation()
  return useCallback((run) => runTitle(run, i18n.language, t), [t, i18n.language])
}
