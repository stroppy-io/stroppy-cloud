import { isApiError, reasonText } from '@api/errors'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import { Alert, Button, EmptyState, Icon, Stack, Text, useStyles2 } from '@grafana/ui'
import { useTranslation } from 'react-i18next'
import { describeError } from './describe-error'

// Uniform error rendering for queries and route errors. Its text is `describeError`'s — the
// same description toasts and forms read: the failure's reason in the console's words, else
// its kind, never the server's English title.

const getStyles = (theme: GrafanaTheme2) => ({
  issues: css({
    margin: 0,
    paddingLeft: theme.spacing(2),
    color: theme.colors.text.secondary,
    fontSize: theme.typography.bodySmall.fontSize,
    overflowWrap: 'anywhere',
  }),
})

export function ErrorState({
  error,
  onRetry,
  compact,
  texts,
}: {
  error: unknown
  onRetry?: () => void
  compact?: boolean
  // The package's words, when the failure is a launch of one known test: a refusal the
  // package declared is said in them.
  texts?: ReadonlyMap<string, string>
}) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const api = isApiError(error) ? error : undefined
  const said = describeError(error, texts)

  // A page of its own for a status without a reason; a reason is always the better title.
  const byStatus =
    api && reasonText(api) === undefined
      ? api.status === 404
        ? t('common.errors.notFound')
        : api.status === 403
          ? t('common.errors.forbidden')
          : api.status === 401
            ? t('common.errors.unauthorized')
            : said.title
      : said.title

  const requestId = said.requestId
  const issues = (
    <ul className={styles.issues}>
      {said.issues.map((issue) => (
        <li key={issue}>{issue}</li>
      ))}
    </ul>
  )

  if (compact) {
    return (
      <Alert
        severity="error"
        title={byStatus}
        buttonContent={onRetry ? t('common.actions.retry') : undefined}
        onRemove={onRetry}
      >
        {said.issues.length > 0 ? issues : said.detail}
        {requestId && (
          <Text color="secondary" variant="bodySmall">
            {' '}
            · {t('common.errors.requestId', { id: requestId })}
          </Text>
        )}
      </Alert>
    )
  }

  return (
    <EmptyState
      variant="not-found"
      image={<Icon name="exclamation-circle" size="xxxl" />}
      message={byStatus}
      button={
        onRetry ? (
          <Button icon="sync" onClick={onRetry}>
            {t('common.actions.retry')}
          </Button>
        ) : undefined
      }
    >
      <Stack direction="column" alignItems="center" gap={0.5}>
        {said.detail && <Text color="secondary">{said.detail}</Text>}
        {said.issues.length > 0 && issues}
        {api && (
          <Text color="secondary" variant="bodySmall">
            {api.code}
            {requestId ? ` · ${t('common.errors.requestId', { id: requestId })}` : ''}
          </Text>
        )}
      </Stack>
    </EmptyState>
  )
}
