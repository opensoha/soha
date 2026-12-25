import { Button, Spin } from 'antd'
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, type ReactNode } from 'react'
import {
  Route,
  Routes,
  UNSAFE_RouteContext,
  useLocation,
  useMatch,
  useNavigate,
  useNavigationType,
} from 'react-router-dom'
import { AnimatedIcon } from '@/components/animated-icon'
import { SplitInspector } from '@/components/split-card-drawer'
import { AuthGuard } from '@/features/auth/auth-guard'
import { useAuthStore } from '@/stores/auth-store'
import { usePlatformScopeStore } from '@/stores/platform-scope-store'
import {
  normalizeSplitPathname,
  previousSplitDetailOffset,
  useSplitDetailStore,
  type SplitDetailLocation,
} from '@/stores/platform-split-detail-store'
import { usePreferencesStore } from '@/stores/preferences-store'
import { getRouteMeta } from './meta'
import {
  getSplitDetailLabel,
  isSplitDetailDefinition,
  matchSplitDetailRoute,
} from './platform-split'
import { registeredRouteDefinitions } from './registry'
import { renderRegisteredRoutes } from './router'

const loadAppLayout = () =>
  import('@/layouts/app-layout').then((module) => ({ default: module.AppLayout }))
const AppLayout = lazy(loadAppLayout)
const loadApplicationEntryReads = () =>
  import('@/features/delivery/applications/entry-reads')
    .then((module) => ({ default: module.ApplicationEntryReads }))
    .catch(() => ({ default: () => null }))
const ApplicationEntryReads = lazy(loadApplicationEntryReads)
const applicationDetail = registeredRouteDefinitions.find(
  (definition) => definition.meta.id === 'application-detail',
)
const ROOT_ROUTE_CONTEXT = { outlet: null, matches: [], isDataRoute: false }

function ApplicationRouteLayout({ splitDetailOverlay }: { splitDetailOverlay?: ReactNode }) {
  const { pathname } = useLocation()
  const applicationMatch = useMatch('/applications/:applicationId')
  const applicationId =
    getRouteMeta(pathname).id === 'application-detail'
      ? applicationMatch?.params.applicationId?.trim()
      : ''
  return (
    <>
      {applicationId ? (
        <Suspense fallback={null}>
          <ApplicationEntryReads applicationId={applicationId} />
        </Suspense>
      ) : null}
      <Suspense fallback={<Spin size="large" fullscreen />}>
        <AppLayout splitDetailOverlay={splitDetailOverlay} />
      </Suspense>
    </>
  )
}

function useSplitDetailOverlay() {
  const realLocation = useLocation()
  const navigationType = useNavigationType()
  const navigate = useNavigate()
  const localeCode = usePreferencesStore((state) => state.localeCode)
  const zh = localeCode === 'zh_CN'
  const currentSessionGeneration = useAuthStore((state) => state.sessionGeneration)
  const currentClusterId = usePlatformScopeStore((state) => state.clusterId)

  const splitDomain = useSplitDetailStore((state) => state.domain)
  const background = useSplitDetailStore((state) => state.background)
  const splitClusterId = useSplitDetailStore((state) => state.clusterId)
  const splitSessionGeneration = useSplitDetailStore((state) => state.sessionGeneration)
  const history = useSplitDetailStore((state) => state.history)
  const historyIndex = useSplitDetailStore((state) => state.historyIndex)
  const detailKey = history[historyIndex]?.key
  const previousDetailOffset = previousSplitDetailOffset(history, historyIndex)
  const armedTarget = useSplitDetailStore((state) => state.armedTarget)
  const armedDomain = useSplitDetailStore((state) => state.armedDomain)
  const armedFromPathname = useSplitDetailStore((state) => state.armedFromPathname)
  const armedFromList = useSplitDetailStore((state) => state.armedFromList)
  const armedClusterId = useSplitDetailStore((state) => state.armedClusterId)
  const armedSessionGeneration = useSplitDetailStore((state) => state.armedSessionGeneration)

  const matchedDetail = useMemo(
    () => matchSplitDetailRoute(realLocation.pathname),
    [realLocation.pathname],
  )
  const matchedDomain = matchedDetail?.domain ?? null
  const isPlatformDomain = matchedDomain === 'platform'
  const lastListLocationRef = useRef<SplitDetailLocation | null>(
    matchedDetail
      ? null
      : {
          pathname: realLocation.pathname,
          search: realLocation.search,
          hash: realLocation.hash,
        },
  )
  const prevRealPathnameRef = useRef(realLocation.pathname)

  const armedMatches = Boolean(
    matchedDetail &&
    armedTarget &&
    normalizeSplitPathname(armedTarget) === normalizeSplitPathname(realLocation.pathname) &&
    armedSessionGeneration === currentSessionGeneration &&
    (!armedDomain || armedDomain === matchedDomain) &&
    (!isPlatformDomain ||
      !armedClusterId ||
      !currentClusterId ||
      armedClusterId === currentClusterId),
  )
  const existingMatches = Boolean(
    matchedDetail &&
    background &&
    splitSessionGeneration === currentSessionGeneration &&
    splitDomain === matchedDomain &&
    (!isPlatformDomain ||
      !splitClusterId ||
      !currentClusterId ||
      splitClusterId === currentClusterId),
  )
  const switchedClusterBackground = useMemo(() => {
    if (
      !matchedDetail ||
      !isPlatformDomain ||
      splitDomain !== 'platform' ||
      !background ||
      splitSessionGeneration !== currentSessionGeneration ||
      !splitClusterId ||
      splitClusterId === currentClusterId
    ) {
      return null
    }
    const params = new URLSearchParams(background.search)
    if (params.has('clusterId') || params.has('namespace') || params.has('namespaces')) {
      if (currentClusterId) params.set('clusterId', currentClusterId)
      else params.delete('clusterId')
      params.delete('namespace')
      params.delete('namespaces')
    }
    const search = params.toString()
    return { ...background, search: search ? `?${search}` : '' }
  }, [
    background,
    currentClusterId,
    currentSessionGeneration,
    isPlatformDomain,
    matchedDetail,
    splitClusterId,
    splitDomain,
    splitSessionGeneration,
  ])
  const candidateBackground = existingMatches
    ? background
    : armedMatches
      ? lastListLocationRef.current
      : null
  const resolvedBackground =
    candidateBackground && !matchSplitDetailRoute(candidateBackground.pathname)
      ? candidateBackground
      : null
  const isSplitActive = Boolean(
    !switchedClusterBackground &&
    matchedDetail &&
    resolvedBackground &&
    resolvedBackground.pathname !== realLocation.pathname,
  )
  const effectiveLocation =
    switchedClusterBackground ?? (isSplitActive ? resolvedBackground : null) ?? realLocation

  useLayoutEffect(() => {
    const pathnameChanged = prevRealPathnameRef.current !== realLocation.pathname
    prevRealPathnameRef.current = realLocation.pathname
    const store = useSplitDetailStore.getState()
    if (switchedClusterBackground) {
      navigate(switchedClusterBackground, { replace: true })
      return
    }
    if (!matchedDetail) {
      lastListLocationRef.current = {
        pathname: realLocation.pathname,
        search: realLocation.search,
        hash: realLocation.hash,
      }
    }
    if (isSplitActive && matchedDetail && resolvedBackground) {
      const nextDetail = {
        key: realLocation.key,
        pathname: realLocation.pathname,
        search: realLocation.search,
        hash: realLocation.hash,
      }
      if (armedMatches && (armedFromList || !store.background)) {
        store.activate(resolvedBackground, nextDetail, {
          domain: matchedDetail.domain,
          clusterId:
            matchedDetail.domain === 'platform' ? (armedClusterId ?? currentClusterId) : null,
          sessionGeneration: currentSessionGeneration,
        })
      } else if (armedMatches || detailKey !== realLocation.key) {
        store.syncDetail(nextDetail, navigationType)
      }
      return
    }
    if (store.background !== null) {
      store.clear()
      return
    }
    const armedScopeInvalid =
      armedSessionGeneration !== currentSessionGeneration ||
      (armedDomain === 'platform' &&
        Boolean(armedClusterId && currentClusterId && armedClusterId !== currentClusterId))
    if (
      armedTarget !== null &&
      (armedScopeInvalid ||
        (pathnameChanged &&
          armedFromPathname !== realLocation.pathname &&
          normalizeSplitPathname(armedTarget) !== normalizeSplitPathname(realLocation.pathname)))
    ) {
      store.clearArmed()
    }
  }, [
    armedClusterId,
    armedDomain,
    armedFromList,
    armedFromPathname,
    armedMatches,
    armedSessionGeneration,
    armedTarget,
    currentClusterId,
    currentSessionGeneration,
    detailKey,
    isSplitActive,
    matchedDetail,
    navigate,
    navigationType,
    realLocation.hash,
    realLocation.key,
    realLocation.pathname,
    realLocation.search,
    resolvedBackground,
    switchedClusterBackground,
  ])

  const appDetailRouteElements = useMemo(
    () =>
      renderRegisteredRoutes('app', {
        filter: isSplitDetailDefinition,
      }),
    [],
  )

  const detailNamespace =
    isSplitActive && isPlatformDomain
      ? matchedDetail?.match.params.namespace?.trim() ||
        new URLSearchParams(realLocation.search).get('namespace')?.trim() ||
        ''
      : ''
  const detailIdentity =
    isSplitActive && matchedDetail
      ? getSplitDetailLabel(matchedDetail.definition, realLocation.pathname)
      : null

  const splitDetailOverlay =
    isSplitActive && matchedDetail && resolvedBackground && detailIdentity ? (
      <SplitInspector
        open
        width={520}
        keepAliveOnPathnameChange
        routeLocationKey={realLocation.key}
        destroyOnHidden
        headerClassName="is-detail-surface"
        bodyClassName="is-detail-surface"
        dataTestId={
          matchedDetail.domain === 'compute'
            ? 'compute-split-detail-inspector'
            : matchedDetail.domain === 'delivery'
              ? 'delivery-split-detail-inspector'
              : 'platform-split-detail-inspector'
        }
        ariaLabel={`${detailIdentity.kind} ${detailIdentity.name}`}
        title={
          <div className="soha-split-detail-title">
            {previousDetailOffset < 0 ? (
              <Button
                type="text"
                size="small"
                className="soha-split-card-drawer__mode-btn soha-icon-trigger"
                icon={<AnimatedIcon name="arrow-left" />}
                aria-label={zh ? '返回上一项' : 'Back to previous item'}
                onClick={() => navigate(previousDetailOffset)}
              />
            ) : null}
            <span className="soha-split-detail-kind">{detailIdentity.kind}</span>
            {detailNamespace ? (
              <span className="soha-split-detail-ns" title={detailNamespace}>
                {detailNamespace}
              </span>
            ) : null}
          </div>
        }
        onOpenFull={() => {
          useSplitDetailStore.getState().clear()
        }}
        onClose={() => {
          // Keep the list matched until React Router commits the navigation.
          navigate({
            pathname: resolvedBackground.pathname,
            search: resolvedBackground.search,
            hash: resolvedBackground.hash,
          })
        }}
      >
        <div
          className={`soha-split-detail-surface${
            matchedDetail.domain === 'compute'
              ? ' is-compute-detail'
              : matchedDetail.domain === 'delivery'
                ? ' is-delivery-detail'
                : ''
          }`}
          key={`${realLocation.pathname}|${detailNamespace}`}
        >
          <UNSAFE_RouteContext.Provider value={ROOT_ROUTE_CONTEXT}>
            <Routes location={realLocation}>
              <Route element={<AuthGuard inInspector />}>{appDetailRouteElements}</Route>
            </Routes>
          </UNSAFE_RouteContext.Provider>
        </div>
      </SplitInspector>
    ) : null

  return { effectiveLocation, splitDetailOverlay }
}

export function AppRouter() {
  const { pathname } = useLocation()
  const applicationMatch = useMatch('/applications/:applicationId')
  const hasSession = useAuthStore((state) => Boolean(state.user))
  const { effectiveLocation, splitDetailOverlay } = useSplitDetailOverlay()
  const appRouteElements = useMemo(() => renderRegisteredRoutes('app'), [])

  useEffect(() => {
    if (!hasSession || !applicationMatch || getRouteMeta(pathname).id !== 'application-detail')
      return
    // These imports only warm static modules. AuthGuard still owns session and permission checks.
    void loadApplicationEntryReads()
    void loadAppLayout().catch(() => {})
    void applicationDetail?.load?.()?.catch(() => {})
  }, [applicationMatch, hasSession, pathname])

  return (
    <Routes location={effectiveLocation}>
      {renderRegisteredRoutes('public')}
      <Route element={<AuthGuard />}>
        {renderRegisteredRoutes('portal')}
        {renderRegisteredRoutes('focus')}
        <Route element={<ApplicationRouteLayout splitDetailOverlay={splitDetailOverlay} />}>
          {appRouteElements}
        </Route>
      </Route>
    </Routes>
  )
}
