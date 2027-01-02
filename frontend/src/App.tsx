import { useState, useEffect, useCallback, useMemo } from 'react'
import { ConfigProvider, theme, App as AntApp, Spin } from 'antd'
import zhCN from 'antd/locale/zh_CN'
import enUS from 'antd/locale/en_US'
import { useTranslation } from 'react-i18next'
import Sidebar from './components/Sidebar/Sidebar'
import DetailPanel from './components/Panel/DetailPanel'
import HomePage from './components/HomePage/HomePage'
import PathModal from './components/PathModal/PathModal'
import SettingsPage from './components/Settings/SettingsPage'
import ProjectsPage from './components/Projects/ProjectsPage'
import FloatingMenu, {
  MenuTarget,
} from './components/FloatingMenu/FloatingMenu'
import { MenuMode, normalizeMenuMode } from './components/FloatingMenu/menuMode'
import { SdkStatus, SdkType, InstallProgress, ScanProgress } from './types/sdk'
import {
  GetAllSdkStatus,
  GetSettings,
  GetAppInfo,
  ApplyWindowTheme,
} from '../wailsjs/go/gui/App'
import { EventsOn } from '../wailsjs/runtime/runtime'
import './i18n'
import './App.css'
import logoImg from './assets/logo.png'

// Remember the last SDK the user opened so "System packages" in the floating
// menu has somewhere to go back to (localStorage; a per-window preference).
const LAST_SDK_KEY = 'svc.lastSdk'

function App() {
  const { i18n, t } = useTranslation()
  const [sdkStatuses, setSdkStatuses] = useState<SdkStatus[]>([])
  const [selectedSdk, setSelectedSdk] = useState<SdkType | null>(null)
  const [installProgressMap, setInstallProgressMap] = useState<
    Record<string, InstallProgress>
  >({})

  const downloadingSdks = useMemo(() => {
    const set = new Set<string>()
    for (const [key, p] of Object.entries(installProgressMap)) {
      if (p.stage !== 'done' && p.stage !== 'error') set.add(key)
    }
    return set
  }, [installProgressMap])
  const [themeMode, setThemeMode] = useState<string>('dark')
  const [language, setLanguage] = useState<string>('zh')
  // Which page is on screen. The old shell kept one boolean per overlay
  // (showSettings / showProjects plus selectedSdk); now that the pages are
  // full-width and the floating menu navigates between them, one view name
  // does the same job and cannot land in two states at once.
  const [view, setView] = useState<'home' | 'sdk' | 'projects' | 'settings'>(
    'home',
  )
  const [showPathModal, setShowPathModal] = useState(false)
  const [initialLoading, setInitialLoading] = useState(true)
  const [minBootDone, setMinBootDone] = useState(false)
  const [scanProgress, setScanProgress] = useState<ScanProgress | null>(null)
  const [appVersion, setAppVersion] = useState('')
  // The optional floating menu (Settings > Floating menu). Off unless the settings
  // file says otherwise; the Settings page flips it live through setFloatingMenu.
  const [floatingMenu, setFloatingMenu] = useState<MenuMode>('off')

  // Load settings + app version on mount
  useEffect(() => {
    GetSettings()
      .then((s) => {
        if (s) {
          setThemeMode(s.theme || 'dark')
          const lang = s.language || 'zh'
          setLanguage(lang)
          i18n.changeLanguage(lang)
          // The same file is written by `svc settings set`; an older file
          // without the field (or a hand-edited value) normalises to "off".
          setFloatingMenu(normalizeMenuMode(s.floatingMenu))
        }
      })
      .catch((e) => console.error('Failed to load settings:', e))
    GetAppInfo()
      .then((info) => {
        if (!info) return
        setAppVersion(info.version)
        const link = document.querySelector(
          "link[rel='icon']",
        ) as HTMLLinkElement | null
        if (link) {
          link.href = `${logoImg}?v=${info.version}`
        }
      })
      .catch((e) => console.error('Failed to load app info:', e))
  }, [i18n])

  useEffect(() => {
    // The inline boot screen in index.html covers the WebView's first paint;
    // drop it now that React has rendered so the app takes over seamlessly.
    document.getElementById('boot')?.remove()

    // Keep the loading state up for a minimum of MIN_LOADING_MS so startup
    // reads as a steady, deliberate loading screen instead of a brief flash.
    const MIN_LOADING_MS = 800
    const t = setTimeout(() => setMinBootDone(true), MIN_LOADING_MS)
    return () => clearTimeout(t)
  }, [])

  // Subscribe BEFORE the refresh effect below runs (declaration order): the
  // backend emits one sdk:scan-progress event per SDK while GetAllSdkStatus
  // scans, and the loading screen shows which SDK is being checked right now.
  useEffect(() => {
    const off = EventsOn('sdk:scan-progress', (p: ScanProgress) =>
      setScanProgress(p),
    )
    return () => off()
  }, [])

  const refreshStatuses = useCallback(async () => {
    try {
      const statuses = await GetAllSdkStatus()
      // Cast from Wails-generated sdk.SdkStatus (sdkType: string) to the
      // frontend SdkStatus (sdkType: SdkType) — the runtime values always
      // carry valid SdkType strings; the Wails models just aren't narrowed.
      setSdkStatuses((statuses || []) as SdkStatus[])
    } catch (e) {
      console.error('Failed to get SDK status:', e)
    }
  }, [])

  useEffect(() => {
    // Mount-time fetch: refreshStatuses resolves async; the finally setState
    // only fires after the request settles, never during render.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    refreshStatuses().finally(() => setInitialLoading(false))
  }, [refreshStatuses])

  // Cross-process invalidation: a CLI command writes the same on-disk state;
  // the backend watcher emits svc:state-changed once it settles. Refetch the
  // sidebar and bump refreshKey so every open panel reloads its own data.
  // Returning focus to the window refreshes too (system PATH changes are not
  // file-visible).
  const [stateRev, setStateRev] = useState(0)
  const bumpRefresh = useCallback(() => {
    refreshStatuses()
    setStateRev((r) => r + 1)
  }, [refreshStatuses])
  useEffect(() => {
    const off = EventsOn('svc:state-changed', bumpRefresh)
    window.addEventListener('focus', bumpRefresh)
    return () => {
      off()
      window.removeEventListener('focus', bumpRefresh)
    }
  }, [bumpRefresh])

  // settings.json is shared with the CLI: re-read the one setting the app
  // shell mirrors itself whenever shared state changes or the window regains
  // focus, so `svc settings set floatingMenu handle` takes effect on return.
  useEffect(() => {
    if (stateRev === 0) return
    GetSettings()
      .then((s) => {
        if (s) setFloatingMenu(normalizeMenuMode(s.floatingMenu))
      })
      .catch(() => {})
  }, [stateRev])

  useEffect(() => {
    // M3: Track timers per-sdkType so multiple done events don't overwrite
    // each other's timer ref, causing a leaked setTimeout.
    const timers = new Map<string, ReturnType<typeof setTimeout>>()
    const off = EventsOn('install:progress', (progress: InstallProgress) => {
      setInstallProgressMap((prev) => ({
        ...prev,
        [progress.sdkType]: progress,
      }))
      if (progress.stage === 'done' || progress.stage === 'error') {
        // Clear any existing timer for this SDK before setting a new one
        const existing = timers.get(progress.sdkType)
        if (existing) clearTimeout(existing)
        const timer = setTimeout(() => {
          refreshStatuses()
          setInstallProgressMap((prev) => {
            const cur = prev[progress.sdkType]
            // A new install for the same SDK may have started within the 2s
            // window; its entry is no longer done/error and must be kept.
            if (cur && cur.stage !== 'done' && cur.stage !== 'error') {
              return prev
            }
            const next = { ...prev }
            delete next[progress.sdkType]
            return next
          })
          timers.delete(progress.sdkType)
        }, 2000)
        timers.set(progress.sdkType, timer)
      }
    })
    return () => {
      off()
      timers.forEach((timer) => clearTimeout(timer))
    }
  }, [refreshStatuses])

  // System theme detection — reactive: updates when OS dark/light changes
  const [systemDark, setSystemDark] = useState(() => {
    if (typeof window !== 'undefined' && window.matchMedia) {
      return window.matchMedia('(prefers-color-scheme: dark)').matches
    }
    return true
  })

  useEffect(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return
    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const handler = (e: MediaQueryListEvent) => setSystemDark(e.matches)
    mq.addEventListener('change', handler)
    return () => mq.removeEventListener('change', handler)
  }, [])

  const isDark = themeMode === 'system' ? systemDark : themeMode === 'dark'

  // Sync the native window chrome with the app theme. Wails v2 only does
  // this on Windows; the Go side implements macOS/Linux (internal/gui).
  // "system" unpins the chrome so matchMedia keeps following the OS.
  useEffect(() => {
    ApplyWindowTheme(themeMode)
  }, [themeMode])

  const antLocale = language === 'zh' ? zhCN : enUS

  const currentStatus = selectedSdk
    ? sdkStatuses.find((s) => s.sdkType === selectedSdk)
    : undefined

  const handleSelectSdk = useCallback((sdk: SdkType) => {
    setSelectedSdk(sdk)
    setView('sdk')
    try {
      window.localStorage.setItem(LAST_SDK_KEY, sdk)
    } catch {
      // A preference only; ignore when storage is unavailable.
    }
  }, [])

  // "System packages" in the floating menu: reopen the SDK the user looked at
  // last, else the first configured one, else the first SDK in the list.
  const openSystem = useCallback(() => {
    setView('sdk')
    setSelectedSdk((current) => {
      if (current) return current
      let last: string | null = null
      try {
        last = window.localStorage.getItem(LAST_SDK_KEY)
      } catch {
        // storage unavailable: fall through to the defaults
      }
      if (last && sdkStatuses.some((s) => s.sdkType === last)) {
        return last as SdkType
      }
      const configured = sdkStatuses.find(
        (s) => s.configured || s.pathConfigured,
      )
      return configured ? configured.sdkType : (sdkStatuses[0]?.sdkType ?? null)
    })
  }, [sdkStatuses])

  const handleNavigate = useCallback(
    (target: MenuTarget) => {
      if (target === 'system') openSystem()
      else setView(target)
    },
    [openSystem],
  )

  return (
    <ConfigProvider
      locale={antLocale}
      theme={{
        cssVar: true,
        algorithm: isDark ? theme.darkAlgorithm : theme.defaultAlgorithm,
        token: {
          colorPrimary: '#1677ff',
        },
        components: {
          Tooltip: {
            colorBgSpotlight: isDark ? 'rgba(0,0,0,0.85)' : '#fff',
            colorTextLightSolid: isDark ? '#fff' : 'rgba(0,0,0,0.88)',
          },
        },
      }}
    >
      {/* The toast sits below the top-centre handle knob (and its tray): at the
          default top:8 it landed right on top of the knob after every settings
          change, and hovering it there kept it from ever fading. */}
      <AntApp message={{ top: 72 }}>
        {initialLoading || !minBootDone ? (
          <div
            className={`app-container ${isDark ? 'dark' : 'light'}`}
            style={{
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              justifyContent: 'center',
              height: '100vh',
              gap: 16,
            }}
          >
            <img
              src={appVersion ? `${logoImg}?v=${appVersion}` : logoImg}
              alt="logo"
              style={{ width: 120, height: 120 }}
            />
            <Spin size="large" />
            <div style={{ fontSize: 15, color: isDark ? '#aaa' : '#666' }}>
              {t('sidebar.loadingSdk')}
            </div>
            {scanProgress && (
              <div style={{ fontSize: 13, color: isDark ? '#666' : '#999' }}>
                {t('sidebar.loadingSdkDetail', {
                  name: scanProgress.displayName,
                  index: scanProgress.index,
                  total: scanProgress.total,
                })}
              </div>
            )}
          </div>
        ) : (
          <div className={`app-container ${isDark ? 'dark' : 'light'}`}>
            {view === 'settings' ? (
              <SettingsPage
                onBack={() => setView('home')}
                onThemeChange={setThemeMode}
                onLanguageChange={setLanguage}
                refreshKey={stateRev}
                onHome={() => setView('home')}
                onNavigate={handleNavigate}
                appVersion={appVersion}
                onFloatingMenuChange={setFloatingMenu}
              />
            ) : view === 'projects' ? (
              <ProjectsPage
                statuses={sdkStatuses}
                refreshKey={stateRev}
                onRefresh={bumpRefresh}
                onHome={() => setView('home')}
                onNavigate={handleNavigate}
                appVersion={appVersion}
              />
            ) : view === 'sdk' && selectedSdk ? (
              <>
                {/* The SDK list column belongs to the detail page now: the
                    other pages are full-width (see the Figma redesign). */}
                <Sidebar
                  statuses={sdkStatuses}
                  selectedSdk={selectedSdk}
                  downloadingSdks={downloadingSdks}
                  appVersion={appVersion}
                  onSelect={handleSelectSdk}
                  onHome={() => setView('home')}
                  onNavigate={handleNavigate}
                />
                <DetailPanel
                  key={selectedSdk}
                  status={currentStatus}
                  isDownloading={
                    currentStatus
                      ? downloadingSdks.has(currentStatus.sdkType)
                      : false
                  }
                  installProgress={
                    currentStatus
                      ? installProgressMap[currentStatus.sdkType] || null
                      : null
                  }
                  onRefresh={refreshStatuses}
                  refreshKey={stateRev}
                />
              </>
            ) : (
              <HomePage
                statuses={sdkStatuses}
                appVersion={appVersion}
                onSelect={handleSelectSdk}
                onOpenPathInfo={() => setShowPathModal(true)}
                onNavigate={handleNavigate}
              />
            )}
            <FloatingMenu
              mode={floatingMenu}
              active={view === 'sdk' ? (selectedSdk ? 'system' : 'home') : view}
              onNavigate={handleNavigate}
              onRefresh={bumpRefresh}
            />
            <PathModal
              refreshKey={stateRev}
              open={showPathModal}
              onClose={() => setShowPathModal(false)}
              onRefresh={refreshStatuses}
            />
          </div>
        )}
      </AntApp>
    </ConfigProvider>
  )
}

export default App
