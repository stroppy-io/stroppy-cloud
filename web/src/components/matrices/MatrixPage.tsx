import { keys } from '@api/queries/keys'
import { type Matrix, type MatrixWrite, presetMutations, presetQueries } from '@api/queries/presets'
import { ErrorState } from '@app/ErrorState'
import { Page, PageFill } from '@app/Page'
import { PageHeader, SectionTitle } from '@app/PageHeader'
import { toast } from '@app/Toaster'
import { Combobox } from '@components/Combobox'
import { FormSection } from '@components/FormSection'
import { ServerErrorAlert } from '@components/ServerErrorAlert'
import { css } from '@emotion/css'
import type { GrafanaTheme2 } from '@grafana/data'
import {
  Button,
  Checkbox,
  ConfirmModal,
  Field,
  IconButton,
  Input,
  LoadingPlaceholder,
  Stack,
  Text,
  TextArea,
  ToolbarButton,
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
import { MatrixGrid } from './MatrixGrid'
import { MatrixLaunchDialog } from './MatrixLaunchDialog'
import {
  axisKind,
  axisProblem,
  axisValues,
  cellCount,
  composition,
  formValuesOf,
  gridRows,
  isNumericKind,
  MACHINE_AXIS,
  matrixBody,
  matrixStepTotal,
} from './matrix-model'
import { useInputKinds } from './useInputKinds'

// Above this many runs a square per run says less than the number does.
const GRID_LIMIT = 240

const getStyles = (theme: GrafanaTheme2) => ({
  axis: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 2fr) minmax(0, 3fr) auto',
    columnGap: theme.spacing(1.5),
    rowGap: theme.spacing(0.5),
    alignItems: 'start',
    '& label': { ...theme.typography.bodySmall, fontWeight: theme.typography.fontWeightMedium },
    '& > button': { alignSelf: 'start' },
  }),
  axisError: css({ gridColumn: '1 / -1' }),
  body: css({
    display: 'grid',
    gridTemplateColumns: 'minmax(0, 3fr) minmax(280px, 2fr)',
    gap: theme.spacing(3),
    alignItems: 'start',
    [theme.breakpoints.down('lg')]: { gridTemplateColumns: 'minmax(0, 1fr)' },
  }),
  form: css({ display: 'flex', flexDirection: 'column', gap: theme.spacing(1), minWidth: 0 }),
  row: css({
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    gap: theme.spacing(1),
    padding: theme.spacing(1, 0),
    borderBottom: `1px solid ${theme.colors.border.weak}`,
    overflowWrap: 'anywhere',
  }),
  pick: css({ maxHeight: theme.spacing(35), overflowY: 'auto' }),
  aside: css({
    display: 'flex',
    flexDirection: 'column',
    gap: theme.spacing(1),
    minWidth: 0,
    background: theme.colors.background.secondary,
    padding: theme.spacing(2),
    borderRadius: theme.shape.radius.default,
  }),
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
  const schemaInfo = useInputKinds(slug, presets)
  const { kinds } = schemaInfo
  return { form, ...schemaInfo }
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
  const [tried, setTried] = useState(false)
  const presets = useQuery(presetQueries.list(slug, undefined))
  const presetList = presets.data?.items ?? []
  const [search, setSearch] = useState('')
  const matches = presetList.filter((p) =>
    `${p.name} ${p.test}`.toLowerCase().includes(search.trim().toLowerCase())
  )
  const names = new Map(presetList.map((p) => [p.id, p.name]))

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
  const { form, kinds, loading, error, groups } = useMatrixForm(slug, matrix, async (body) => {
    await save.mutateAsync(body)
  })

  const values = useStore(form.baseStore, (s) => s.values)
  const body = matrixBody(values, kinds)
  const problems = values.axes.map((axis, i) =>
    axisProblem(
      axis,
      axisKind(axis, kinds),
      values.axes.slice(0, i).map((row) => row.input)
    )
  )
  const invalid = problems.some(Boolean)
  const dirty = !matrix || invalid || JSON.stringify(body) !== JSON.stringify(storedWrite(matrix))
  const draft = composition(body, 30)
  const total = cellCount(body)
  const cannotSave = save.isPending || (values.axes.length > 0 && (loading || !!error))
  // A save with a wrong axis says what is wrong at every axis and puts the
  // cursor at the first one, instead of a button that does nothing.
  const submit = () => {
    const first = problems.findIndex(Boolean)
    if (first < 0) return void form.handleSubmit()
    setTried(true)
    document
      .getElementById(
        problems[first] === 'input' || problems[first] === 'duplicate'
          ? `axis-${first}`
          : `values-${first}`
      )
      ?.focus()
  }
  // The cells as they would launch now: read on request, admission changes.
  const previewOptions = presetQueries.preview(slug, matrix?.id ?? '')
  const preview = useQuery({
    ...previewOptions,
    queryKey: [...previewOptions.queryKey, matrix?.updated_at ?? '', String(dirty)],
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
    <Page fill width="wide">
      <PageHeader
        icon="layer-group"
        title={matrix?.name ?? t('matrices.new')}
        actions={
          writable && (
            <Stack gap={1} alignItems="center">
              {matrix && (
                <IconButton
                  name="trash-alt"
                  aria-label={t('common.actions.delete')}
                  tooltip={t('common.actions.delete')}
                  onClick={() => setConfirmDelete(true)}
                />
              )}
              {dirty && matrix && (
                <ToolbarButton variant="canvas" onClick={() => form.reset(formValuesOf(matrix))}>
                  {t('matrices.discard')}
                </ToolbarButton>
              )}
              {!dirty && (
                <Button
                  variant="secondary"
                  icon="check-circle"
                  disabled={preview.isFetching}
                  onClick={() => void preview.refetch()}
                >
                  {t('matrices.checkCells')}
                </Button>
              )}
              {dirty ? (
                <Button icon="save" disabled={cannotSave} onClick={submit}>
                  {t('common.actions.save')}
                </Button>
              ) : (
                <Button icon="play" onClick={() => setShowLaunch(true)}>
                  {t('matrices.launch')}
                </Button>
              )}
            </Stack>
          )
        }
      />
      <PageFill scroll>
        <div className={styles.body}>
          <form
            className={styles.form}
            onSubmit={(e) => {
              e.preventDefault()
              if (writable && dirty && !cannotSave) submit()
            }}
          >
            <FormSection
              title={t('matrices.form.presets')}
              value={t('matrices.form.selected', { count: values.presets.length })}
            >
              <form.Field name="presets">
                {(field) => (
                  <Field
                    description={t('matrices.form.presetsHint')}
                    invalid={!!firstError(field.state.meta)}
                    error={firstError(field.state.meta)}
                    htmlFor={field.name}
                    required
                  >
                    <Stack direction="column" gap={1}>
                      <Input
                        id={field.name}
                        value={search}
                        placeholder={t('matrices.form.find')}
                        onChange={(e) => setSearch(e.currentTarget.value)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter') e.preventDefault()
                        }}
                      />
                      {presets.isError ? (
                        <ErrorState
                          error={presets.error}
                          compact
                          onRetry={() => void presets.refetch()}
                        />
                      ) : presets.isPending ? (
                        <LoadingPlaceholder text={t('common.misc.loading')} />
                      ) : (
                        <>
                          <Stack alignItems="center" justifyContent="space-between">
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              disabled={!writable || !matches.length}
                              onClick={() =>
                                field.handleChange([
                                  ...new Set([...field.state.value, ...matches.map((p) => p.id)]),
                                ])
                              }
                            >
                              {t('matrices.form.select', { count: matches.length })}
                            </Button>
                            <Button
                              type="button"
                              variant="secondary"
                              fill="text"
                              size="sm"
                              disabled={!writable || !field.state.value.length}
                              onClick={() => field.handleChange([])}
                            >
                              {t('matrices.form.clear')}
                            </Button>
                          </Stack>
                          <div className={styles.pick}>
                            {matches.map((p) => (
                              <div className={styles.row} key={p.id}>
                                <Checkbox
                                  label={p.name}
                                  description={p.test}
                                  disabled={!writable}
                                  value={field.state.value.includes(p.id)}
                                  onChange={(e) =>
                                    field.handleChange(
                                      e.currentTarget.checked
                                        ? [...field.state.value, p.id]
                                        : field.state.value.filter((id) => id !== p.id)
                                    )
                                  }
                                />
                              </div>
                            ))}
                          </div>
                          {!matches.length && (
                            <Text color="secondary">{t('matrices.form.none')}</Text>
                          )}
                          {presets.data?.next_cursor && <Text>{t('matrices.form.partial')}</Text>}
                        </>
                      )}
                    </Stack>
                  </Field>
                )}
              </form.Field>
            </FormSection>
            <FormSection title={t('matrices.form.axes')}>
              <form.Field name="axes">
                {(field) => (
                  <Stack direction="column" gap={1.5}>
                    {!field.state.value.length && (
                      <Text color="secondary">{t('matrices.form.axesHint')}</Text>
                    )}
                    {field.state.value.map((axis, index) => {
                      const kind = axisKind(axis, kinds)
                      const setValues = (next: string[]) =>
                        field.handleChange(
                          field.state.value.map((row, at) =>
                            at === index ? { ...row, values: next } : row
                          )
                        )
                      const inputId = `axis-${index}`,
                        valuesId = `values-${index}`
                      const disabled = !writable || !kind || loading
                      return (
                        <div className={styles.axis} key={index}>
                          <label htmlFor={inputId}>{t('matrices.form.axisInput')}</label>
                          <label htmlFor={valuesId}>{t('matrices.form.axisValues')}</label>
                          <span />
                          <Combobox
                            id={inputId}
                            aria-label={t('matrices.form.axisInput')}
                            value={axis.input || null}
                            disabled={!writable || loading}
                            options={[...kinds, [MACHINE_AXIS, 'machine'] as const]
                              .filter(
                                ([key]) =>
                                  key === axis.input ||
                                  !values.axes.some((row) => row.input === key)
                              )
                              .map(([key, kind]) =>
                                key === MACHINE_AXIS
                                  ? {
                                      value: key,
                                      label: t('matrices.form.machineAxis'),
                                      description: t('matrices.form.machineAxisHint'),
                                    }
                                  : { value: key, label: key, description: kind }
                              )}
                            onChange={(option) => {
                              if (option && option.value !== axis.input)
                                field.handleChange(
                                  field.state.value.map((row, at) =>
                                    at === index ? { input: option.value, values: [] } : row
                                  )
                                )
                            }}
                          />
                          {kind === 'bool' ? (
                            <Stack alignItems="center" gap={2}>
                              {['true', 'false'].map((v) => (
                                <Checkbox
                                  key={v}
                                  id={v === 'true' ? valuesId : undefined}
                                  disabled={disabled}
                                  label={v}
                                  value={axis.values.includes(v)}
                                  onChange={(e) =>
                                    setValues(
                                      e.currentTarget.checked
                                        ? [...axis.values, v]
                                        : axis.values.filter((item) => item !== v)
                                    )
                                  }
                                />
                              ))}
                            </Stack>
                          ) : isNumericKind(kind) || !kind ? (
                            <Input
                              id={valuesId}
                              disabled={disabled}
                              placeholder={kind ? t('matrices.form.numbers') : ''}
                              value={axis.values.join(',')}
                              onChange={(e) => setValues(axisValues(e.currentTarget.value, kind))}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter') e.preventDefault()
                              }}
                            />
                          ) : (
                            <TextArea
                              id={valuesId}
                              disabled={disabled}
                              rows={2}
                              value={axis.values.join('\n')}
                              placeholder={
                                kind === 'machine'
                                  ? t('matrices.form.machines')
                                  : t('matrices.form.lines')
                              }
                              onChange={(e) => setValues(axisValues(e.currentTarget.value, kind))}
                            />
                          )}
                          <Button
                            type="button"
                            icon="trash-alt"
                            fill="text"
                            variant="secondary"
                            tooltip={t('common.actions.remove')}
                            aria-label={`${t('common.actions.remove')} ${
                              axis.input === MACHINE_AXIS
                                ? t('matrices.form.machineAxis')
                                : axis.input
                            }`}
                            disabled={!writable}
                            onClick={() =>
                              field.handleChange(field.state.value.filter((_, at) => at !== index))
                            }
                          />
                          {problems[index] && (tried || axis.values.length > 0) && (
                            <div className={styles.axisError} role="alert">
                              <Text color="error" variant="bodySmall">
                                {t(
                                  `matrices.form.problem.${
                                    problems[index] === 'value'
                                      ? kind === 'machine'
                                        ? 'machine'
                                        : isNumericKind(kind)
                                          ? 'number'
                                          : 'text'
                                      : problems[index]
                                  }`
                                )}
                              </Text>
                            </div>
                          )}
                        </div>
                      )
                    })}
                    <div>
                      <Button
                        size="sm"
                        variant="secondary"
                        icon="plus"
                        type="button"
                        disabled={!writable || loading || kinds.size + 1 <= values.axes.length}
                        onClick={() =>
                          field.handleChange([...field.state.value, { input: '', values: [] }])
                        }
                      >
                        {t('matrices.form.addAxis')}
                      </Button>
                    </div>
                    {error && <ErrorState error={error} compact />}
                    {!loading && !error && values.presets.length > 0 && !kinds.size && (
                      <Text color="secondary">{t('matrices.form.noCommon')}</Text>
                    )}
                    {values.axes
                      .filter((a) => a.input && a.input !== MACHINE_AXIS && !kinds.has(a.input))
                      .map((axis) => (
                        <Text key={axis.input} color="warning">
                          {axis.input}:{' '}
                          {values.presets
                            .filter(
                              (_, i) =>
                                !groups[i]?.some(
                                  (input) =>
                                    input.key === axis.input &&
                                    input.kind ===
                                      groups[0]?.find((item) => item.key === axis.input)?.kind
                                )
                            )
                            .map((id) => names.get(id) ?? id)
                            .join(', ')}
                        </Text>
                      ))}
                  </Stack>
                )}
              </form.Field>
            </FormSection>
            <FormSection title={t('matrices.form.identity')} value={values.name} folded={!!matrix}>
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
            </FormSection>
            <form.Subscribe selector={(s) => s.errorMap.onServer}>
              {(serverError) => <ServerErrorAlert error={serverError} />}
            </form.Subscribe>
          </form>
          <aside className={styles.aside}>
            <SectionTitle>
              {t('matrices.form.presets')} · {values.presets.length}
            </SectionTitle>
            {presets.isPending ? (
              <LoadingPlaceholder text={t('common.misc.loading')} />
            ) : values.presets.length === 0 ? (
              <Text color="secondary">{t('matrices.form.presetsRequired')}</Text>
            ) : (
              <>
                {values.presets.map((id) => (
                  <div className={styles.row} key={id}>
                    {names.get(id) ?? id}
                    {writable && (
                      <IconButton
                        name="times"
                        aria-label={`${t('common.actions.remove')} ${names.get(id) ?? id}`}
                        onClick={() =>
                          form.setFieldValue(
                            'presets',
                            values.presets.filter((item) => item !== id)
                          )
                        }
                      />
                    )}
                  </div>
                ))}
                {!invalid && (
                  <>
                    <Text weight="medium">{t('matrices.form.cells', { count: total })}</Text>
                    {total <= GRID_LIMIT && (
                      <MatrixGrid
                        label={t('matrices.form.cells', { count: total })}
                        rows={gridRows(composition(body, GRID_LIMIT), (row) => row.id).map(
                          ([id, cells]) => ({
                            key: id,
                            name: names.get(id) ?? id,
                            cells: cells.map((cell, index) => ({
                              key: String(index),
                              title: cell.changes || (names.get(id) ?? id),
                            })),
                          })
                        )}
                      />
                    )}
                  </>
                )}
                {!invalid && body.axes?.length ? (
                  <>
                    {draft.length < total && (
                      <Text color="secondary">
                        {t('matrices.form.preview', { shown: draft.length, total })}
                      </Text>
                    )}
                    {draft.map((row, index) => (
                      <div key={index} className={styles.row}>
                        <Text color="secondary">{index + 1}</Text>
                        {values.presets.length > 1 && draft[index - 1]?.id !== row.id && (
                          <Text>{names.get(row.id) ?? row.id}</Text>
                        )}
                        <Text>{row.changes}</Text>
                      </div>
                    ))}
                  </>
                ) : null}
                {dirty && <Text color="secondary">{t('matrices.saveToCheck')}</Text>}
              </>
            )}
          </aside>
        </div>
        {!dirty &&
          (preview.isFetching ? (
            <LoadingPlaceholder text={t('common.misc.loading')} />
          ) : preview.isError ? (
            <ErrorState error={preview.error} compact onRetry={() => void preview.refetch()} />
          ) : (
            preview.data && (
              <>
                {expected !== undefined && (
                  <Text>{t('matrices.stepTotal', { time: formatDuration(expected / 1000) })}</Text>
                )}
                <MatrixCells slug={slug} cells={preview.data.cells} />
              </>
            )
          ))}
      </PageFill>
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
