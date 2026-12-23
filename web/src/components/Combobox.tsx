import { type ComboboxOption, Combobox as GrafanaCombobox } from '@grafana/ui'

type ComboboxProps<T extends string | number> = Parameters<typeof GrafanaCombobox<T>>[0]

// Grafana's own answers `undefined` when Enter is pressed right after typing
// while the chosen option was far down the list: its highlight still points
// where the filtered list has ended. That is no choice, so no handler hears it.
export function Combobox<T extends string | number>(props: ComboboxProps<T>) {
  if (props.isClearable) {
    const { onChange } = props
    return (
      <GrafanaCombobox
        {...props}
        onChange={(option: ComboboxOption<T> | null) => {
          if (option !== undefined) onChange(option)
        }}
      />
    )
  }
  const { onChange } = props
  return (
    <GrafanaCombobox
      {...props}
      onChange={(option) => {
        if (option !== undefined) onChange(option)
      }}
    />
  )
}
