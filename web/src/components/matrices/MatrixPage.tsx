import { keys } from '@api/queries/keys'
import { type Matrix, type MatrixWrite, presetMutations, presetQueries } from '@api/queries/presets'
import { ErrorState } from '@app/ErrorState'
import { Page } from '@app/Page'
import { PageHeader } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Alert,
  Button,
  Combobox,
  ConfirmModal,
  Field,
  IconButton,
  InlineField,
  Input,
  LoadingPlaceholder,
  MultiCombobox,
  Stack,
  TagsInput,
  Text,
  TextArea,
  ToolbarButton,
  Tooltip,
  useStyles2,
} from '@grafana/ui'
import { applyServerErrors, firstError, REWARD_EARLY } from '@helpers/form'
import { formatDuration } from '@helpers/format'
import { useTenant } from '@hooks/useTenant'
import { useForm, useStore } from '@tanstack/react-form'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { MatrixCells } from './MatrixCells'
import { MatrixLaunchDialog } from './MatrixLaunchDialog'
import { cellCount, formValuesOf, matrixBody, matrixStepTotal } from './matrix-model'
import { useInputKinds } from './useInputKinds'

const getStyles = (theme: GrafanaTheme2) => ({
  body: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 3fr) minmax(280px, 2fr)',
    gap: theme.spacing(3),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  form: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(2), maxWidth: 760 }),
  aside: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(2), minWidth: 0 }),
})

// The stored matrix as the body that would write it.
function storedWrite(matrix: Matrix): MatrixWrite {
  const body: MatrixWrite = {
    name: matrix.name,
    presets: [...matrix.presets],
    axes: matrix.axes ?? [],
  }
  if (matrix.description) body.description = matrix.description
  return body
}

// The form of one matrix and the kinds of the inputs its presets take.
function useMatrixForm(
  slug: string,
  saved: Matrix | undefined,
  onSave: (body: MatrixWrite) => Promise<void>
) {
  const { t } = useTranslation()
  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t('matrices.form.nameRequired'))
          .max(128, t('common.validation.max', { max: 128 })),
        description: z.string().max(2048, t('common.validation.max', { max: 2048 })),
        presets: z.array(z.string()).min(1, t('matrices.form.presetsRequired')),
      }),
    [t]
  )

  const form = useForm({
    defaultValues: saved
      ? formValuesOf(saved)
      : {
          name: '',
          description: '',
          presets: [],
          axes: [],
        },
    validators: {
      onDynamic: ({ value }) => {
        const parsed = schema.safeParse(value)
        return parsed.success
          ? undefined
          : parsed.error.issues.map((issue) => ({
              message: issue.message,
              path: issue.path.join('.'),
            }))
      },
    },
    ...REWARD_EARLY,
    onSubmit: async ({ value, formApi }) => {
      // `kinds` is read below in the same hook: the latest at the submit.
      const body = matrixBody(value, kinds)
      try {
        await onSave(body)
      } catch (e) {
        applyServerErrors(formApi, e, t('common.errors.generic'))
      }
    },
  })
  const presets = useStore(form.baseStore, (state) => state.values.presets)
  const kinds = useInputKinds(slug, presets)

  return { form, kinds }
}

export function MatrixPage({ slug, id }: { slug: string; id: string }) {
  const { t } = useTranslation()
  const isNew = id === 'new'
  const stored = useQuery({ ...presetQueries.matrix(slug, id), enabled: !isNew })

  if (!isNew && stored.isPending) {
    return (
      <Page width="wide">
        <LoadingPlaceholder text={t('common.misc.loading')} />
      </Page>
    )
  }
  if (stored.isError) {
    return (
      <Page width="wide">
        <ErrorState error={stored.error} onRetry={() => void stored.refetch()} />
      </Page>
    )
  }

  return <MatrixEditor key={stored.data?.id ?? 'new'} slug={slug} matrix={stored.data} />
}

// One matrix: which presets, across which values of which inputs — and,
// once saved, what each cell would launch.
export function MatrixEditor({ slug, matrix }: { slug: string; matrix: Matrix | undefined }) {
  const { t } = useTranslation()
  const styles = useStyles2(getStyles)
  const { can } = useTenant()
  const client = useQueryClient()
  const navigate = useNavigate()
  const writable = can('run')
  const [showLaunch, setShowLaunch] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const presets = useQuery(presetQueries.list(slug, undefined))
  const presetList = presets.data?.items ?? []

  const save = useMutation({
    mutationFn: (body: MatrixWrite) =>
      matrix
        ? presetMutations.replaceMatrix(slug, matrix.id, body)
        : presetMutations.createMatrix(slug, body),
    onSuccess: async (saved) => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      toast.success(t('matrices.saved'))
      if (!matrix) {
        void navigate({
          to: '/t/$slug/matrices/$id',
          params: { slug, id: saved.id },
          replace: true,
        })
      }
    },
    onError: (e) => toast.error(e),
  })
  const { form, kinds } = useMatrixForm(slug, matrix, async (body) => {
    await save.mutateAsync(body)
  })

  // The cells as they would launch now: read on request, admission changes.
  const preview = useQuery({
    ...presetQueries.preview(slug, matrix?.id ?? ''),
    enabled: false,
  })
  const expected = matrixStepTotal(preview.data?.cells ?? [])
  const remove = useMutation({
    mutationFn: () => presetMutations.removeMatrix(slug, matrix?.id ?? ''),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: keys.t(slug) })
      void navigate({ to: '/t/$slug/matrices', params: { slug } })
    },
    onError: (e) => toast.error(e),
  })

  return (
    <Page width="wide">
      <PageHeader
        icon="layer-group"
        title={matrix?.name ?? t('matrices.new')}
        subtitle={matrix?.description}
        actions={
          <Stack alignItems="center" gap={1}>
            {matrix && writable && (
              <Tooltip content={t('common.actions.delete')}>
                <IconButton
                  name="trash-alt"
                  onClick={() => setConfirmDelete(true)}
                  aria-label={t('common.actions.delete')}
                />
              </Tooltip>
            )}
            {writable && (
              <>
                {matrix && (
                  <ToolbarButton variant="canvas" onClick={() => form.reset()}>
                    {t('matrices.discard')}
                  </ToolbarButton>
                )}
                <form.Subscribe selector={(s) => s.values}>
                  {(values) => {
                    const dirty =
                      matrix === undefined ||
                      JSON.stringify(matrixBody(values, kinds)) !==
                        JSON.stringify(storedWrite(matrix))
                    const run = (
                      <Button
                        icon="play"
                        disabled={!matrix || dirty}
                        onClick={() => setShowLaunch(true)}
                      >
                        {t('matrices.launch')}
                      </Button>
                    )
                    return dirty && matrix ? (
                      <Tooltip content={t('matrices.saveFirst')}>{run}</Tooltip>
                    ) : (
                      run
                    )
                  }}
                </form.Subscribe>
                <form.Subscribe selector={(s) => s.canSubmit}>
                  {(canSubmit) => (
                    <Button
                      variant="secondary"
                      icon="save"
                      disabled={!canSubmit || save.isPending}
                      onClick={() => void form.handleSubmit()}
                    >
                      {t('common.actions.save')}
                    </Button>
                  )}
                </form.Subscribe>
              </>
            )}
          </Stack>
        }
      />
      <div className={styles.body}>
        <form
          className={styles.form}
          onSubmit={(e) => {
            e.preventDefault()
            void form.handleSubmit()
          }}
        >
          <form.Field name="name">
            {(field) => (
              <Field
                label={t('matrices.form.name')}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
                htmlFor={field.name}
                required
              >
                <Input
                  id={field.name}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  readOnly={!writable}
                  placeholder={t('matrices.form.namePlaceholder')}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="description">
            {(field) => (
              <Field
                label={t('matrices.form.description')}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
                htmlFor={field.name}
              >
                <TextArea
                  id={field.name}
                  rows={2}
                  value={field.state.value}
                  onBlur={field.handleBlur}
                  readOnly={!writable}
                  onChange={(e) => field.handleChange(e.currentTarget.value)}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="presets">
            {(field) => (
              <Field
                label={t('matrices.form.presets')}
                description={t('matrices.form.presetsHint')}
                invalid={!!firstError(field.state.meta)}
                error={firstError(field.state.meta)}
                htmlFor={field.name}
                required
              >
                <MultiCombobox
                  id={field.name}
                  value={field.state.value}
                  options={presetList.map((preset) => ({
                    value: preset.id,
                    label: preset.name,
                    description: preset.test,
                  }))}
                  loading={presets.isPending}
                  disabled={!writable}
                  placeholder={t('matrices.form.presetsPlaceholder')}
                  onChange={(options) => field.handleChange(options.map((option) => option.value))}
                />
              </Field>
            )}
          </form.Field>
          <form.Field name="axes">
            {(field) => (
              <Field label={t('matrices.form.axes')} description={t('matrices.form.axesHint')}>
                <Stack direction="column" gap={1}>
                  {field.state.value.map((axis, index) => (
                    <Stack key={index} alignItems="flex-end" wrap="wrap" gap={1}>
                      <InlineField label={t('matrices.form.axisInput')} disabled={!writable}>
                        <Combobox
                          value={axis.input || null}
                          isClearable
                          createCustomValue
                          options={[...kinds.keys()].map((key) => ({ value: key, label: key }))}
                          onChange={(option) =>
                            field.handleChange(
                              field.state.value.map((row, at) =>
                                at === index ? { ...row, input: option?.value ?? '' } : row
                              )
                            )
                          }
                        />
                      </InlineField>
                      <InlineField
                        label={t('matrices.form.axisValues')}
                        disabled={!writable}
                        tooltip={t('matrices.form.axisValuesHint')}
                      >
                        <TagsInput
                          tags={axis.values}
                          placeholder={t('matrices.form.valuesPlaceholder')}
                          onChange={(tags) =>
                            field.handleChange(
                              field.state.value.map((row, at) =>
                                at === index ? { ...row, values: tags } : row
                              )
                            )
                          }
                        />
                      </InlineField>
                      <IconButton
                        name="trash-alt"
                        tooltip={t('common.actions.remove')}
                        aria-label={t('common.actions.remove')}
                        disabled={!writable}
                        onClick={() =>
                          field.handleChange(field.state.value.filter((_row, at) => at !== index))
                        }
                      />
                    </Stack>
                  ))}
                  <div>
                    <Button
                      size="sm"
                      variant="secondary"
                      icon="plus"
                      disabled={!writable}
                      onClick={() =>
                        field.handleChange([...field.state.value, { input: '', values: [] }])
                      }
                    >
                      {t('matrices.form.addAxis')}
                    </Button>
                  </div>
                  <form.Subscribe selector={(s) => s.values}>
                    {(values) => (
                      <Text color="secondary" variant="bodySmall">
                        {t('matrices.form.cells', { count: cellCount(matrixBody(values, kinds)) })}
                      </Text>
                    )}
                  </form.Subscribe>
                </Stack>
              </Field>
            )}
          </form.Field>
          <form.Subscribe selector={(s) => s.errorMap.onServer}>
            {(serverError) => <ServerErrorAlert error={serverError} />}
          </form.Subscribe>
        </form>
        <aside className={styles.aside}>
          {matrix ? (
            <>
              <Stack justifyContent="flex-end">
                <Button
                  variant="secondary"
                  icon="check-circle"
                  onClick={() => void preview.refetch()}
                >
                  {t('matrices.checkCells')}
                </Button>
              </Stack>
              {preview.isFetching && <LoadingPlaceholder text={t('common.misc.loading')} />}
              {preview.isError && (
                <ErrorState error={preview.error} onRetry={() => void preview.refetch()} compact />
              )}
              {preview.data && (
                <>
                  {expected !== undefined && (
                    <Text color="secondary">
                      {t('matrices.stepTotal', { time: formatDuration(expected / 1000) })}
                    </Text>
                  )}
                  <MatrixCells slug={slug} cells={preview.data.cells} />
                </>
              )}
            </>
          ) : (
            <Alert severity="info" title={t('matrices.saveToCheck')} />
          )}
        </aside>
      </div>
      {showLaunch && matrix && (
        <MatrixLaunchDialog slug={slug} matrix={matrix} onClose={() => setShowLaunch(false)} />
      )}
      {confirmDelete && matrix && (
        <ConfirmModal
          isOpen
          title={t('matrices.deleteTitle', { name: matrix.name })}
          body={t('matrices.deleteBody')}
          confirmText={t('common.actions.delete')}
          onConfirm={() => remove.mutate()}
          onDismiss={() => setConfirmDelete(false)}
        />
      )}
    </Page>
  )
}
