import { useCallback, useEffect, useState } from 'react'

export type ImportSummary = {
  revision: number
  scenario: string
  before: string
  after: string
  scope: 'auto' | 'page' | 'dialog'
  discover: boolean
  regions: number
  pending: number
  masks: number
  valueMasks: number
  dates: boolean
  allow: number
  issues: number
  state: boolean
  dialog: boolean
  ignoreTime: string
  defaultMasks: boolean
  maxTiles: number
  timeout: number
}

export type SceneImport = {
  scene?: ImportSummary
  busy: boolean
  error: string
  pick: () => Promise<void>
  clear: () => Promise<void>
  sync: (next?: ImportSummary) => void
}

const scopeNames: Record<string, string> = { auto: '自动识别', page: '整页', dialog: '仅当前弹窗' }
const timeNames: Record<string, string> = { off: '正常对比', seconds: '只忽略秒数', time: '忽略时分秒' }
const fallbackError = '无法读取场景文件，请检查文件、权限和大小后重试。'

export function importFailure(status: number, text: string): string {
  const clean = text.trim()
  if ((status === 400 || status === 409) && clean) return clean
  if (status === 413) return '场景文件超过 4 MiB 上限。'
  return fallbackError
}

export function useImportedScene(): SceneImport {
  const [scene, setScene] = useState<ImportSummary>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const sync = useCallback((next?: ImportSummary) => setScene(next), [])

  useEffect(() => {
    let active = true
    fetch('/api/capture').then(async response => {
      if (!response.ok) throw new Error()
      const state: { import?: ImportSummary } = await response.json()
      if (active) setScene(state.import)
    }).catch(() => {})
    return () => { active = false }
  }, [])

  async function pick() {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      const response = await fetch('/api/capture/import', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}',
      })
      if (!response.ok) throw new Error(importFailure(response.status, await response.text()))
      const state: { import?: ImportSummary } = await response.json()
      setScene(state.import)
    } catch (reason) {
      setError(reason instanceof Error && reason.message ? reason.message : fallbackError)
    } finally {
      setBusy(false)
    }
  }

  async function clear() {
    const previous = scene
    setError('')
    if (!previous) return
    setBusy(true)
    setScene(undefined)
    try {
      const response = await fetch('/api/capture/clearimport', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}',
      })
      if (!response.ok) throw new Error(importFailure(response.status, await response.text()))
    } catch (reason) {
      // Keep the displayed summary consistent when the server rejected the
      // clear request; a later capture still replaces the staged config.
      setScene(previous)
      setError(reason instanceof Error && reason.message ? reason.message : fallbackError)
    } finally {
      setBusy(false)
    }
  }

  return { scene, busy, error, pick, clear, sync }
}

export function ImportedScene({ scene, busy, error, pick, clear, showPick = true }: SceneImport & { showPick?: boolean }) {
  return <section className="scene-import" aria-label="自定义场景导入">
    {showPick && <button type="button" className="secondary import-pick" disabled={busy} onClick={() => { void pick() }}>
      {busy ? '正在读取场景文件…' : '导入场景文件'}
    </button>}
    {error && <p role="alert" className="warning">{error}</p>}
    {scene && <div className="import-summary" role="status">
      <div className="actions">
        <strong>{scene.scenario}</strong>
        <button type="button" className="secondary" disabled={busy} onClick={() => { void clear() }}>取消导入</button>
      </div>
      <dl>
        <div><dt>旧版来源</dt><dd><code>{scene.before}</code></dd></div>
        <div><dt>新版来源</dt><dd><code>{scene.after}</code></dd></div>
        <div><dt>采集范围</dt><dd>{scopeNames[scene.scope] ?? '自动识别'}</dd></div>
        <div><dt>区域</dt><dd>{scene.discover ? '自动发现' : scene.regions + ' 个'}
          {scene.pending ? ' · 待确认 ' + scene.pending + ' 项' : ''}</dd></div>
        <div><dt>规则</dt><dd>强制遮挡 {scene.masks} 条 · 自定义 {scene.valueMasks} 条{scene.dates ? ' · 忽略日期' : ''}</dd></div>
        <div><dt>遮挡设置</dt><dd>{timeNames[scene.ignoreTime] ?? '正常对比'} · 默认遮挡{scene.defaultMasks ? '开启' : '关闭'}</dd></div>
        <div><dt>页面约束</dt><dd>{scene.state ? '含状态标记' : '无状态标记'} · {scene.dialog ? '含弹窗选择器' : '无弹窗选择器'} · 允许来源 {scene.allow} 个</dd></div>
        <div><dt>采集限制</dt><dd>每区 {scene.maxTiles} 块 · 时限 {scene.timeout} 秒{scene.issues ? ' · 发现异常 ' + scene.issues + ' 项' : ''}</dd></div>
      </dl>
      <p className="hint">仅展示脱敏摘要。在已绑定并授权的 Edge 上确认采集时应用，不导航页面。</p>
    </div>}
  </section>
}
