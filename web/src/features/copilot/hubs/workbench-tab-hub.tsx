import { Suspense, type ReactNode, useMemo } from 'react'
import { Empty, Spin, Tabs } from 'antd'
import { useSearchParams } from 'react-router-dom'
import '../copilot-pages.css'

export interface WorkbenchHubTab {
  key: string
  label: string
  /** Whether the tab is shown in the top switcher bar during normal browsing. */
  visible: boolean
  /** Whether a direct URL deep link (?tab=<key>) may still render the tab (e.g. to show feature gate feedback). */
  allowDirectLink?: boolean
  render: () => ReactNode
}

export function WorkbenchTabHub({
  tabs,
  ariaLabel,
  heading,
  tabAliases,
}: {
  tabs: WorkbenchHubTab[]
  ariaLabel: string
  heading?: string
  tabAliases?: Record<string, string>
}) {
  const [searchParams, setSearchParams] = useSearchParams()
  const rawRequestedTab = searchParams.get('tab')?.trim() || ''
  const requestedTab = (rawRequestedTab && tabAliases?.[rawRequestedTab]) || rawRequestedTab

  const visibleTabs = useMemo(() => tabs.filter((tab) => tab.visible), [tabs])

  const activeTab = useMemo(() => {
    if (requestedTab) {
      const visibleMatch = visibleTabs.find((tab) => tab.key === requestedTab)
      if (visibleMatch) return visibleMatch
      const directMatch = tabs.find((tab) => tab.key === requestedTab && tab.allowDirectLink)
      if (directMatch) return directMatch
    }
    return visibleTabs[0] ?? tabs.find((tab) => tab.allowDirectLink)
  }, [requestedTab, tabs, visibleTabs])

  const handleChange = (key: string) => {
    const next = new URLSearchParams(searchParams)
    if (visibleTabs[0] && key === visibleTabs[0].key) {
      next.delete('tab')
    } else {
      next.set('tab', key)
    }
    setSearchParams(next, { replace: true })
  }

  const showSwitcher = visibleTabs.length > 1
  const activeInVisible = Boolean(activeTab && visibleTabs.some((tab) => tab.key === activeTab.key))
  const fallbackNode = (
    <div className="soha-section-center">
      <Spin />
    </div>
  )

  return (
    <div className="soha-workbench-hub">
      {heading ? <h1 className="soha-workbench-hub__sr-only">{heading}</h1> : null}
      {showSwitcher && activeTab && activeInVisible ? (
        <Tabs
          activeKey={activeTab.key}
          aria-label={ariaLabel}
          className="soha-resource-tabs"
          destroyOnHidden
          onChange={handleChange}
          items={visibleTabs.map((tab) => ({
            key: tab.key,
            label: tab.label,
            children: (
              <div className="soha-workbench-hub__body">
                <Suspense fallback={fallbackNode}>{tab.render()}</Suspense>
              </div>
            ),
          }))}
        />
      ) : (
        <>
          {showSwitcher ? (
            <Tabs
              activeKey={activeTab?.key}
              aria-label={ariaLabel}
              className="soha-resource-tabs is-header-only"
              onChange={handleChange}
              items={visibleTabs.map((tab) => ({
                key: tab.key,
                label: tab.label,
              }))}
            />
          ) : null}
          <div className="soha-workbench-hub__body">
            <Suspense fallback={fallbackNode}>{activeTab ? activeTab.render() : null}</Suspense>
          </div>
        </>
      )}
      {!activeTab ? (
        <div className="soha-workbench-hub__body">
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="当前没有可访问的功能" />
        </div>
      ) : null}
    </div>
  )
}
