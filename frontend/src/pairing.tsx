import { useEffect, useState } from 'react'
import { Outcome } from './offline'
import { OutputSettings, useOutputDraft, type OutputAction, type OutputDraft, type OutputState } from './output'
import './pairing.css'

const labels = { before: '旧版', after: '新版' }
const categories = { ambiguous: '配对歧义', added: '疑似新增', removed: '疑似删除' }
type Side = keyof typeof labels
type Item = { id: string, category: keyof typeof categories, size: [number, number] }
type Catalog = { threshold: number, items: Record<Side, Item[]> }
type Pairs = Record<string, string>
export type PairingState = OutputState & {
  paths: { source?: string, output?: string }
  catalog?: Catalog
  revision: number
  pairs: Pairs
  dirty: boolean
  autoFillWarning?: string
  running: boolean
  progress: { stage: string, percent: number }
  error?: string
  result?: Parameters<typeof Outcome>[0]['result']
}
type Action = 'source' | OutputAction | 'add' | 'remove' | 'reset' | 'run' | 'cancel' | 'open'
type ChangeBody = { before?: string, after?: string } | OutputDraft
type Change = (action: Action, body?: ChangeBody) => Promise<PairingState | undefined>
type Preview = { endpoint: string, url?: string, partial?: boolean, error?: string }
const endpoint = '/api/pairing'

async function request(action?: Action, revision?: number, body?: ChangeBody): Promise<PairingState> {
  const response = await (action ? fetch(endpoint + '/' + action, {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ revision, ...body }),
  }) : fetch(endpoint))
  if (!response.ok) throw new Error(await response.text())
  return response.json()
}

// Keep the same scale across both previews. The original-size toggle switches
// each pane to scrolling at one source pixel per CSS pixel.
export function previewWidth(item: Item, other?: Item) {
  const [w, h] = item.size
  const width = Math.max(w, other?.size[0] ?? 0)
  const height = Math.max(h, other?.size[1] ?? 0)
  return 'min(' + w + 'px, ' + (w / width * 100) + '%, ' + (200 * w / height) + 'px)'
}

function usePreview(revision: number, side: Side, index: number) {
  const path = index < 0 ? '' : endpoint + '/preview/' + side + '/' + index + '?revision=' + revision
  const [preview, setPreview] = useState<Preview>()
  useEffect(() => {
    setPreview(undefined)
    if (!path) return
    const controller = new AbortController()
    let url = ''
    async function load() {
      try {
        const response = await fetch(path, { signal: controller.signal })
        if (!response.ok) throw new Error()
        const blob = await response.blob()
        if (controller.signal.aborted) return
        url = URL.createObjectURL(blob)
        const img = new Image()
        img.src = url
        await img.decode()
        if (!controller.signal.aborted) {
          setPreview({ endpoint: path, url, partial: response.headers.get('X-Preview-Partial') !== 'false' })
        }
      } catch {
        if (!controller.signal.aborted) setPreview({ endpoint: path, error: '预览失败，请核对原任务的截图分块。' })
      }
    }
    void load()
    return () => {
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [path])
  return preview?.endpoint === path ? preview : undefined
}

export function firstFree(items: Catalog['items'], pairs: Pairs) {
  const old = new Set(Object.keys(pairs)), current = new Set(Object.values(pairs))
  const left = items.before.findIndex(item => !old.has(item.id))
  const right = items.after.findIndex(item => !current.has(item.id))
  if (left >= 0 && right >= 0) return { before: left, after: right }
  const link = Object.entries(pairs)[0]
  return {
    before: link ? items.before.findIndex(i => i.id === link[0]) : left,
    after: link ? items.after.findIndex(i => i.id === link[1]) : right,
  }
}

function PairEditor({ task, catalog, locked, change }: {
  task: PairingState, catalog: Catalog, locked: boolean, change: Change
}) {
  const { pairs, revision } = task
  const { items } = catalog
  const [choice, choose] = useState(() => firstFree(items, pairs))
  const [actual, setActual] = useState(false)
  const previews = {
    before: usePreview(revision, 'before', choice.before),
    after: usePreview(revision, 'after', choice.after),
  }
  const left = items.before[choice.before]?.id
  const right = items.after[choice.after]?.id
  const links = Object.entries(pairs)
  const used = links.some(([a, b]) => a === left || b === right)
  const ready = previews.before?.url && previews.after?.url
  const select = (before: string, after: string) => choose({
    before: items.before.findIndex(i => i.id === before),
    after: items.after.findIndex(i => i.id === after),
  })
  async function edit(action: 'add' | 'remove' | 'reset', a?: string, b?: string) {
    const next = await change(action, { before: a, after: b })
    if (!next) return
    if (action === 'remove' && a && b) select(a, b)
    else choose(firstFree(items, next.pairs))
  }

  return <>
    <div className="actions review-controls">
      <h2>单侧截图 <span>原报告阈值 {catalog.threshold}</span></h2>
      <label><input type="checkbox" checked={actual} onChange={e => setActual(e.target.checked)}/> 原尺寸</label>
    </div>
    <div className="sides">
      {(['before', 'after'] as const).map(side => {
        const item = items[side][choice[side]]
        const opposite = side === 'before' ? 'after' : 'before'
        const preview = previews[side]
        return <section className={side} key={side}>
          <h3><span className="dot"/>{labels[side]} <span>{items[side].length} 个区域</span></h3>
          {item ? <>
            <select aria-label={'选择' + labels[side] + '区域'} value={choice[side]} disabled={locked}
              onChange={e => choose({ ...choice, [side]: +e.target.value })}>
              {items[side].map((c, i) => <option value={i} key={c.id}>
                {c.id} · {categories[c.category]} · {c.size.join(' × ')}
                {links.some(([a, b]) => (side === 'before' ? a : b) === c.id) && ' · 已配对'}
              </option>)}
            </select>
            <div className={actual ? 'review-image actual' : 'review-image'}>
              {preview?.url ? <img src={preview.url} alt={labels[side] + ' ' + item.id + ' 脱敏截图'}
                style={actual ? undefined : { width: previewWidth(item, items[opposite][choice[opposite]]) }}/>
                : <p role="status">{preview?.error || '正在拼接预览…'}</p>}
            </div>
            {preview?.partial && <p className="warning">采集不完整，请核对灰色范围。</p>}
          </> : <p className="hint">没有可配对的单侧截图。</p>}
        </section>
      })}
    </div>
    <div className="actions review-add">
      <span>{!left || !right ? '需两侧都有单侧截图才能配对。' : used
        ? '已选区域存在配对，更改前请先解除。' : '请核对两侧截图。相同编号不代表同一区域。'}</span>
      <button className="secondary" disabled={locked || used || !ready} onClick={() => edit('add', left, right)}>添加配对</button>
    </div>
    <div className="actions review-controls">
      <h2>人工配对 <span>{links.length} 对</span></h2>
      <button disabled={locked || !task.dirty} className="review-link" onClick={() => edit('reset')}>恢复原配对</button>
    </div>
    {links.length ? <div className="review-links">{links.map(([a, b]) =>
      <div key={a} className="actions">
        <button aria-pressed={a === left && b === right} disabled={locked} onClick={() => select(a, b)}>旧版 {a}　↔　新版 {b}</button>
        <button className="review-link" aria-label={'解除旧版 ' + a + ' 与新版 ' + b + ' 配对'} disabled={locked}
          onClick={() => edit('remove', a, b)}>解除</button>
      </div>)}</div> : <p className="hint">尚未配对。未配对的截图会保留为单侧证据。</p>}
  </>
}

export function PairWorkspace({ task, busy, change }: {
  task?: PairingState, busy: boolean, change: Change
}) {
  const locked = busy || !task || task.running
  const settings = useOutputDraft()
  return <>
    <header>
      <h1>手动配对</h1>
      <button className="secondary" disabled={locked} onClick={() => change('source')}>
        {task?.catalog ? '更换原任务目录' : '选择原任务目录'}
      </button>
    </header>
    <p className="hint">仅使用已脱敏的 v1 任务。离线重算沿用原阈值，结果保存在新目录中。灰色表示遮挡、缺块或其他不可比范围。</p>
    {task?.catalog ? <>
      <code className="review-source">{task.paths.source}</code>
      <PairEditor key={task.revision} catalog={task.catalog} task={task} change={change} locked={locked}/>
      <OutputSettings task={task} output={task.paths.output} disabled={locked} change={change} settings={settings}/>
      <div className="actions review-footer">
        {task.running ? <>
          <div className="running" role="status"><progress max={100} value={task.progress.percent}/>{task.progress.stage || '正在准备…'}</div>
          <button className="secondary" disabled={busy} onClick={() => change('cancel')}>取消重算</button>
        </> : <>
          <span>{task.dirty ? '保留原任务和未配对的截图。' : '添加或解除配对后可重新对比。'}</span>
          <button className="primary" disabled={locked || !task.dirty || !task.paths.output}
            onClick={() => change('run', settings.draft)}>重新对比</button>
        </>}
      </div>
      {task.error && <p role="alert" className="warning">{task.error}</p>}
      {task.result && <Outcome result={task.result} open={() => change('open')} disabled={busy}/>}
      {task.result && task.openWarning && <p className="warning" role="alert">{task.openWarning}</p>}
    </> : <div className="review-empty">
      <svg viewBox="0 0 116 82" width="100" fill="none" strokeWidth="1.6" aria-hidden="true">
        <rect x="4" y="5" width="44" height="72" rx="5" stroke="#7795ce" fill="white"/>
        <rect x="68" y="5" width="44" height="72" rx="5" stroke="#4aa996" fill="white"/>
        <path d="M12 17h24M12 25h16M12 57h28M12 65h20M76 17h28M76 25h20M76 57h24M76 65h16" stroke="#c0cfe7" strokeWidth="4"/>
        <rect x="10" y="34" width="32" height="14" rx="2" fill="#dbe7fa"/>
        <rect x="74" y="34" width="32" height="14" rx="2" fill="#cbece5"/>
        <path d="M35 41h46m-5-5 5 5-5 5m-36 0-5-5 5-5" stroke="#2355c3"/>
      </svg>
      <div>
        <h2>复核未自动配对的区域</h2>
        <p className="hint">选择含 manifest.json 和两侧快照的任务目录，查看单侧截图，再为新旧区域建立一对一关系。</p>
        {task?.autoFillWarning && <p className="warning" role="alert">{task.autoFillWarning}</p>}
      </div>
    </div>}
  </>
}

export function Pairing() {
  const [task, setTask] = useState<PairingState>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (busy || error || (task && !task.running)) return
    let active = true
    const timer = setTimeout(async () => {
      try {
        const current = await request()
        if (active) setTask(current)
      } catch {
        if (active) setError('无法读取配对进度，请刷新。')
      }
    }, task ? 300 : 0)
    return () => { active = false; clearTimeout(timer) }
  }, [busy, error, task])

  async function change(action?: Action, body?: ChangeBody) {
    setBusy(true)
    setError('')
    try {
      const next = await request(action, task?.revision, body)
      setTask(next)
      return next
    } catch (e) {
      setError(e instanceof Error ? e.message : '配对操作失败，请重试。')
    } finally {
      setBusy(false)
    }
  }
  return <>
    <PairWorkspace task={task} busy={busy} change={change}/>
    {error && <p className="warning" role="alert">{error} <button onClick={() => change()}>刷新</button></p>}
  </>
}
