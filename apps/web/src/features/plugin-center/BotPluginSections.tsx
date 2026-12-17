import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  archivePlugin,
  fetchIsMaintainer,
  fetchLocal,
  fetchMe,
  fetchMergeRequestPage,
  fetchSettingsContributions,
  fetchStorePage,
  type BotScope,
  type MergeRequestItem,
  type PluginRow,
  type SettingsContribution,
} from './api'
import { ConfirmProvider, useConfirm } from './ConfirmDialog'
import { MergeRequestsView } from './MergeRequestsView'
import { MyPluginsView } from './MyPluginsView'
import { PluginCard } from './PluginCard'
import { toast } from './plugin-sdk'
import { matchQuery } from './pluginRules'
import { filterSections, PluginSectionBody, toSections } from './SettingsView'
import { usePluginActions } from './usePluginActions'
import './app.css'

export type BotPluginTocItem = { id: string; title: string }

export type BotSettingsTab = 'bot' | 'plugins' | 'installed' | 'store' | 'mrs'

type BotPluginSectionsProps = {
  botId: string
  terminal?: string
  pane: BotSettingsTab
  query: string
  focusPlugin: string
  focusSeq: number
  setAnchor: (id: string) => (el: HTMLElement | null) => void
  scrollTo: (id: string) => void
  onToc: (items: BotPluginTocItem[]) => void
  onPending: (count: number) => void
  onOpenSettings: (plugin: string) => void
}

/** 插件设置表单，以及本地、商店、待合并。bot 资料在助手设置页，不在这里。 */
export function BotPluginSections(props: BotPluginSectionsProps) {
  if (!props.botId) return null
  return (
    <ConfirmProvider key={props.botId}>
      <BotPluginSectionsBody {...props} />
    </ConfirmProvider>
  )
}

function BotPluginSectionsBody({
  botId,
  terminal,
  query,
  pane,
  focusPlugin,
  focusSeq,
  setAnchor,
  scrollTo,
  onToc,
  onPending,
  onOpenSettings,
}: BotPluginSectionsProps) {
  const confirm = useConfirm()
  const [contributions, setContributions] = useState<SettingsContribution[]>([])
  const [localRows, setLocalRows] = useState<PluginRow[]>([])
  const [storeRows, setStoreRows] = useState<PluginRow[]>([])
  const [mrs, setMrs] = useState<MergeRequestItem[]>([])
  const [maintainer, setMaintainer] = useState(false)
  const [username, setUsername] = useState('')
  const [error, setError] = useState('')
  const [delistId, setDelistId] = useState('')

  const scope = useMemo<BotScope>(() => ({ botId, terminal: terminal || undefined }), [botId, terminal])

  const reload = useCallback(async () => {
    try {
      const [settings, local, store, requests, me, canMaintain] = await Promise.all([
        fetchSettingsContributions(scope),
        fetchLocal(scope),
        fetchStorePage('', 1, scope),
        fetchMergeRequestPage('', 1),
        fetchMe().catch(() => ({ username: '', gitlabUrl: '', group: '', dir: '' })),
        fetchIsMaintainer(),
      ])
      setContributions(settings)
      setLocalRows(local)
      setStoreRows(store.items)
      setMrs(requests.items)
      onPending(requests.total || requests.items.length)
      setUsername(me.username || '')
      setMaintainer(canMaintain)
      setError('')
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }, [onPending, scope])

  useEffect(() => {
    void reload()
  }, [botId, reload])

  const { run, busyId } = usePluginActions(scope, reload)

  const sections = useMemo(
    () => filterSections(toSections(contributions), pane === 'plugins' ? query : ''),
    [contributions, pane, query],
  )
  const configurable = useMemo(
    () => new Set(contributions.map((row) => row.plugin)),
    [contributions],
  )
  const visibleStore = useMemo(
    () => storeRows.filter((row) => matchQuery(row, query)),
    [storeRows, query],
  )

  useEffect(() => {
    onToc(pane === 'plugins' ? sections.map((row) => ({ id: row.id, title: row.title })) : [])
  }, [onToc, pane, sections])

  useEffect(() => {
    if (pane !== 'plugins') return
    const name = focusPlugin.trim()
    if (!name) return
    const hit = sections.find((row) => row.plugin === name)
    if (hit) scrollTo(hit.id)
  }, [focusPlugin, focusSeq, pane, scrollTo, sections])

  const delist = async (row: PluginRow) => {
    const ok = await confirm({
      title: '下架插件',
      message: `归档仓库 ${row.name}？归档后商店不再展示，已安装的助手继续可用。`,
      confirmLabel: '下架',
    })
    if (!ok) return
    setDelistId(row.id)
    try {
      await archivePlugin(row.projectId)
      toast(`已下架「${row.displayName || row.name}」`, 'success')
      await reload()
    } catch (err) {
      toast('下架失败：' + (err instanceof Error ? err.message : String(err)), 'error')
    } finally {
      setDelistId('')
    }
  }

  return (
    <>
      {error ? (
        <p className="pc-error" role="alert">
          {error}
        </p>
      ) : null}
      {pane === 'plugins' && !query.trim() && !sections.length && !error ? (
        <p className="pc-empty">这个助手还没有可配置的插件</p>
      ) : null}
      {pane === 'plugins'
        ? sections.map((section) => (
            <section
              key={`${botId}:${section.id}`}
              className="host-bot-settings-section"
              ref={setAnchor(section.id)}
            >
              <h2 className="host-bot-settings-heading">{section.title}</h2>
              {section.description ? <p className="host-bot-settings-desc">{section.description}</p> : null}
              <PluginSectionBody section={section} scope={scope} />
            </section>
          ))
        : null}
      {pane === 'installed' ? (
        <MyPluginsView
          scope={scope}
          query={query}
          rows={localRows}
          busyId={busyId}
          configurable={configurable}
          onAction={(action, row) => void run(action, row)}
          onOpen={onOpenSettings}
          onChanged={reload}
        />
      ) : null}
      {pane === 'store' ? (
        visibleStore.length ? (
          visibleStore.map((row) => (
            <PluginCard
              key={row.id}
              row={row}
              tab="store"
              busy={busyId === row.id}
              configurable={false}
              onAction={(action) => void run(action, row)}
              onOpen={() => onOpenSettings(row.name)}
            >
              {maintainer ? (
                <button
                  type="button"
                  className="pc-btn is-sm is-danger-ghost"
                  disabled={busyId === row.id || delistId !== ''}
                  onClick={() => void delist(row)}
                >
                  {delistId === row.id ? '下架中…' : '下架'}
                </button>
              ) : null}
            </PluginCard>
          ))
        ) : (
          <p className="pc-empty">{query.trim() ? '无匹配插件' : '暂无商店插件'}</p>
        )
      ) : null}
      {pane === 'mrs' ? (
        <MergeRequestsView
          filter={query}
          searching={query.trim().length > 0}
          maintainer={maintainer}
          username={username}
          items={mrs}
          onChanged={reload}
        />
      ) : null}
    </>
  )
}
