import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Alert, App, Button, Empty, Popconfirm, Select, Spin, Tag } from 'antd'
import {
  DeleteOutlined,
  FolderAddOutlined,
  FolderOutlined,
  PlusOutlined,
} from '@ant-design/icons'
import { useTranslation } from 'react-i18next'
import {
  AddProject,
  GetProjects,
  InstallSdk,
  PruneProjects,
  RemoveProject,
  SelectLocalDir,
  SetProjectPin,
  UnsetProjectPin,
} from '../../../wailsjs/go/gui/App'
import { errMsg } from '../../utils/error'
import { sdkDisplayNames } from '../../constants/sdk'
import { ProjectView } from '../../types/project'
import { SdkStatus } from '../../types/sdk'
import { useSlidingPill } from '../common/useSlidingPill'
import SidebarHeader, { NavSection } from '../common/SidebarHeader'

// The dot in the project list uses the SDK list's dot language: green when
// every pinned version is installed, red when a pin is missing or the project
// cannot be read, yellow when the project pins nothing yet.
function projectStatusClass(view: ProjectView): string {
  if (view.error) return 'not-configured'
  if (view.sdks.some((r) => r.missing)) return 'not-configured'
  if (Object.keys(view.pins).length === 0) return 'path-only'
  return 'configured'
}

interface ProjectsPageProps {
  statuses: SdkStatus[]
  // Bumped by the app whenever the shared on-disk state changes (state
  // watcher, window focus, refresh button, a pin written by the CLI), which
  // is the signal to refetch the project list.
  refreshKey: number
  // Tells the app a project action landed: it refetches the SDK statuses and
  // bumps refreshKey, which reloads this page too.
  onRefresh: () => void
  onHome: () => void
  onNavigate: (target: NavSection) => void
  /** Same cache-busting version the other pages use for the header logo. */
  appVersion?: string
}

const ProjectsPage: React.FC<ProjectsPageProps> = ({
  statuses,
  refreshKey,
  onRefresh,
  onHome,
  onNavigate,
  appVersion,
}) => {
  const { t } = useTranslation()
  const { message: msgApi } = App.useApp()
  const [projects, setProjects] = useState<ProjectView[]>([])
  const [selected, setSelected] = useState<string | null>(null)
  // The list column carries the same sliding pill as the settings nav and the
  // SDK list (useSlidingPill).
  const listRef = useRef<HTMLDivElement | null>(null)
  const [loading, setLoading] = useState(true)
  const [addSdk, setAddSdk] = useState<string | undefined>(undefined)
  const [addVersion, setAddVersion] = useState<string | undefined>(undefined)

  const load = useCallback(async () => {
    try {
      const views = ((await GetProjects()) || []) as unknown as ProjectView[]
      setProjects(views)
      setSelected((cur) => {
        if (cur && views.some((v) => v.path === cur)) return cur
        return views.length > 0 ? views[0].path : null
      })
    } catch (e) {
      msgApi.error(t('project.loadFail', { error: errMsg(e) }))
    } finally {
      setLoading(false)
    }
  }, [msgApi, t])

  useEffect(() => {
    // Refetch on mount and whenever refreshKey changes (CLI wrote a pin, a
    // project was added, the user pressed refresh).
    // eslint-disable-next-line react-hooks/set-state-in-effect
    load()
  }, [load, refreshKey])

  const installedOf = useCallback(
    (sdk: string): string[] =>
      statuses.find((s) => s.sdkType === sdk)?.installedVersions || [],
    [statuses],
  )

  const selectedView = useMemo(
    () => projects.find((p) => p.path === selected) || null,
    [projects, selected],
  )
  const pinnedSdks = useMemo(
    () =>
      selectedView
        ? selectedView.sdks.filter((r) => r.projectVersion !== '')
        : [],
    [selectedView],
  )
  const unpinnedSdks = useMemo(
    () =>
      selectedView
        ? selectedView.sdks.filter((r) => r.projectVersion === '')
        : [],
    [selectedView],
  )

  const pinFileOf = (view: ProjectView): string =>
    view.hasFile ? view.file : `${view.path}/.svc.toml`

  const handleAdd = async () => {
    try {
      const dir = await SelectLocalDir()
      if (!dir) return
      await AddProject(dir)
      msgApi.success(t('project.addSuccess', { path: dir }))
      setSelected(dir)
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(errMsg(e))
    }
  }

  // One-click clean-up for registrations whose directory has been deleted or
  // moved away: `svc use` registers the folder it pins, so a repository that
  // is later removed otherwise keeps a red row in the list forever.
  const handlePrune = async () => {
    try {
      const removed = await PruneProjects()
      msgApi.success(t('project.pruneSuccess', { count: removed.length }))
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(errMsg(e))
    }
  }

  const handleRemove = async (view: ProjectView) => {
    try {
      await RemoveProject(view.path)
      msgApi.success(t('project.removeSuccess', { path: view.path }))
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(errMsg(e))
    }
  }

  const handlePin = async (sdk: string, version: string) => {
    if (!selectedView) return
    try {
      await SetProjectPin(selectedView.path, sdk, version)
      msgApi.success(
        t('project.pinSuccess', {
          sdk: sdkDisplayNames[sdk] || sdk,
          version,
          file: pinFileOf(selectedView),
        }),
      )
      setAddSdk(undefined)
      setAddVersion(undefined)
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(errMsg(e))
    }
  }

  const handleUnpin = async (sdk: string, version: string) => {
    if (!selectedView) return
    try {
      await UnsetProjectPin(selectedView.path, sdk)
      msgApi.success(
        t('project.unpinSuccess', {
          sdk: sdkDisplayNames[sdk] || sdk,
          version,
          file: pinFileOf(selectedView),
        }),
      )
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(errMsg(e))
    }
  }

  const handleInstall = async (sdk: string, version: string) => {
    try {
      await InstallSdk(sdk, version)
      msgApi.success(
        t('detail.installSuccess', {
          sdk: sdkDisplayNames[sdk] || sdk,
          version,
        }),
      )
      onRefresh()
      await load()
    } catch (e) {
      msgApi.error(t('detail.installFail', { error: errMsg(e) }))
    }
  }

  // Registrations whose directory no longer exists; the banner above the
  // detail pane offers to unregister them in one go.
  const missingCount = useMemo(
    () => projects.filter((p) => p.missing).length,
    [projects],
  )

  const pill = useSlidingPill(
    listRef,
    selected ?? '',
    projects.map((p) => p.path).join('|'),
  )

  // The shell (header with the logo, the 260px column, the page title) is
  // rendered from the first frame: swapping it for a centred spinner while
  // GetProjects is in flight made the logo area blink on every switch to this
  // page. Only the two data areas wait for the list.
  return (
    <div className="projects-page">
      <div className="projects-body">
        <div className="project-list">
          <SidebarHeader
            appVersion={appVersion}
            active="projects"
            onHome={onHome}
            onNavigate={onNavigate}
          />
          {/* Same anatomy as the SDK list on the detail page: the header sits
              flush at the top of the 260px column and only the rows scroll. */}
          <div className="project-list-scroll" ref={listRef}>
            {loading ? (
              <div className="loading-container">
                <Spin size="small" />
              </div>
            ) : (
              <>
                {pill.rect && (
                  <span
                    aria-hidden="true"
                    className={`sliding-pill${pill.animated ? '' : ' no-anim'}`}
                    style={{
                      transform: `translate(${pill.rect.x}px, ${pill.rect.y}px)`,
                      width: pill.rect.w,
                      height: pill.rect.h,
                    }}
                  />
                )}
                {projects.map((p) => (
                  <div
                    key={p.path}
                    role="button"
                    tabIndex={0}
                    data-pill-key={p.path}
                    className={`project-item ${p.path === selected ? 'active' : ''}`}
                    onClick={() => setSelected(p.path)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' || e.key === ' ') {
                        e.preventDefault()
                        setSelected(p.path)
                      }
                    }}
                  >
                    <span
                      className="sdk-item-icon"
                      style={{ background: '#1677ff22', color: '#1677ff' }}
                    >
                      <FolderOutlined />
                    </span>
                    <div className="sdk-item-info">
                      <div className="project-item-name">{p.name}</div>
                      <div className="project-item-path">{p.path}</div>
                    </div>
                    <span
                      className={`sdk-item-status ${projectStatusClass(p)}`}
                    />
                  </div>
                ))}
              </>
            )}
          </div>
        </div>

        <div className="projects-main">
          <div className="projects-header">
            <div>
              <h2>{t('project.title')}</h2>
              <p className="projects-hint">{t('project.hint')}</p>
            </div>
            <Button icon={<FolderAddOutlined />} onClick={handleAdd}>
              {t('project.add')}
            </Button>
          </div>

          {missingCount > 0 && (
            <div className="projects-missing-banner">
              <Alert
                type="warning"
                showIcon
                message={t('project.missingBanner', { count: missingCount })}
                action={
                  <Popconfirm
                    title={t('project.confirmPrune', { count: missingCount })}
                    description={t('project.confirmPruneDesc')}
                    okText={t('app.confirm')}
                    cancelText={t('app.cancel')}
                    onConfirm={handlePrune}
                  >
                    <Button size="small">{t('project.pruneAction')}</Button>
                  </Popconfirm>
                }
              />
            </div>
          )}

          {loading ? null : projects.length === 0 ? (
            <div className="projects-empty">
              <Empty description={t('project.empty')} />
            </div>
          ) : (
            selectedView && (
              <div className="project-detail">
                <div className="project-detail-header">
                  <div className="project-detail-titles">
                    <div className="project-detail-path">
                      {selectedView.path}
                    </div>
                    <div className="project-detail-file">
                      {selectedView.hasFile
                        ? selectedView.file
                        : t('project.noFile')}
                    </div>
                  </div>
                  <Popconfirm
                    title={t('project.confirmRemove', {
                      path: selectedView.path,
                    })}
                    description={t('project.confirmRemoveDesc')}
                    okText={t('app.confirm')}
                    cancelText={t('app.cancel')}
                    onConfirm={() => handleRemove(selectedView)}
                  >
                    <Button danger size="small" icon={<DeleteOutlined />}>
                      {t('project.remove')}
                    </Button>
                  </Popconfirm>
                </div>

                {selectedView.error && (
                  <Alert
                    type="error"
                    showIcon
                    message={selectedView.error}
                    style={{ marginTop: 12 }}
                  />
                )}

                {pinnedSdks.length === 0 ? (
                  <div className="project-no-pins">{t('project.noPins')}</div>
                ) : (
                  <div className="project-pin-list">
                    {pinnedSdks.map((res) => {
                      const installed = installedOf(res.sdk)
                      const displayName =
                        sdkDisplayNames[res.sdk] || res.displayName
                      const versions = installed.includes(res.projectVersion)
                        ? installed
                        : [res.projectVersion, ...installed]
                      return (
                        <div className="project-pin-row" key={res.sdk}>
                          <div className="project-pin-sdk">
                            <div className="project-pin-name">
                              {displayName}
                            </div>
                            <div className="project-pin-global">
                              {`${t('project.columnGlobal')}: ${
                                res.globalVersion || t('project.stateNone')
                              }`}
                            </div>
                          </div>
                          <Select
                            size="small"
                            style={{ width: 130 }}
                            value={res.projectVersion}
                            options={versions.map((v) => ({
                              value: v,
                              label: v,
                            }))}
                            onChange={(v) => handlePin(res.sdk, v)}
                          />
                          <Tag
                            color={res.missing ? 'error' : 'success'}
                            style={{ marginInlineEnd: 0 }}
                          >
                            {res.missing
                              ? t('project.stateMissing')
                              : t('project.stateInstalled')}
                          </Tag>
                          {res.missing && (
                            <Button
                              size="small"
                              type="primary"
                              onClick={() =>
                                handleInstall(res.sdk, res.projectVersion)
                              }
                            >
                              {t('project.install', {
                                version: res.projectVersion,
                              })}
                            </Button>
                          )}
                          <Popconfirm
                            title={t('project.confirmUnpin', {
                              sdk: displayName,
                              version: res.projectVersion,
                              file: pinFileOf(selectedView),
                            })}
                            description={t('project.confirmUnpinDesc')}
                            okText={t('app.confirm')}
                            cancelText={t('app.cancel')}
                            onConfirm={() =>
                              handleUnpin(res.sdk, res.projectVersion)
                            }
                          >
                            <Button size="small" icon={<DeleteOutlined />}>
                              {t('project.unpin')}
                            </Button>
                          </Popconfirm>
                        </div>
                      )
                    })}
                  </div>
                )}

                {unpinnedSdks.length > 0 && (
                  <div className="project-add-pin">
                    <Select
                      placeholder={t('project.pickSdk')}
                      style={{ width: 150 }}
                      value={addSdk}
                      onChange={(v) => {
                        setAddSdk(v)
                        setAddVersion(undefined)
                      }}
                      options={unpinnedSdks.map((r) => ({
                        value: r.sdk,
                        label: sdkDisplayNames[r.sdk] || r.displayName,
                      }))}
                    />
                    <Select
                      placeholder={t('project.pickVersion')}
                      style={{ width: 130 }}
                      value={addVersion}
                      disabled={!addSdk}
                      onChange={(v) => setAddVersion(v)}
                      options={installedOf(addSdk || '').map((v) => ({
                        value: v,
                        label: v,
                      }))}
                      notFoundContent={t('project.noInstalled')}
                    />
                    <Button
                      type="primary"
                      icon={<PlusOutlined />}
                      disabled={!addSdk || !addVersion}
                      onClick={() =>
                        addSdk && addVersion && handlePin(addSdk, addVersion)
                      }
                    >
                      {t('project.addPin')}
                    </Button>
                  </div>
                )}
              </div>
            )
          )}
        </div>
      </div>
    </div>
  )
}

export default ProjectsPage
