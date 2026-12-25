import {
  WorkbenchListToolbar,
  type WorkbenchListToolbarProps,
  type WorkbenchToolbarSearchConfig,
} from '@/components/workbench-list-toolbar'
import './compute-foundation.css'

export type ComputeToolbarSearchConfig = WorkbenchToolbarSearchConfig
export type ComputeListToolbarProps = WorkbenchListToolbarProps

/** Single-line integrated top bar replacing standalone query panels in Compute views. */
export function ComputeListToolbar({ search, className, ...rest }: ComputeListToolbarProps) {
  return (
    <WorkbenchListToolbar
      {...rest}
      className={['soha-compute-toolbar', className].filter(Boolean).join(' ')}
      search={
        search
          ? {
              ...search,
              className: ['soha-compute-toolbar__search', search.className]
                .filter(Boolean)
                .join(' '),
            }
          : undefined
      }
    />
  )
}
