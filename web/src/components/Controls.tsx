import type { ReactNode } from 'react'

// The child of a Grafana `Field` that holds several controls or plain
// content. `Field` clones its child with `invalid`; a bare element would put
// that onto the DOM, so this one takes it and draws a block.
export function Controls({
  children,
  className,
}: {
  children: ReactNode
  className?: string
  invalid?: boolean
}) {
  return <div className={className}>{children}</div>
}
