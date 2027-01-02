import { useEffect, useState } from 'react'
import { ProbeResult, type Probe } from './probe'
import { captureAccess, CaptureWorkspace, useCapture, type Scope } from './capture'
import type { SceneImport } from './scene'

type Tab = { key: string, number: number, title: string, origin: string }
type Pair = { before: string, after: string }
export type DialogCandidate = {
  tag: string
  reason: string
  width: number
  height: number
  frames: number
  hasTitle: boolean
}
export type DialogList = { count: number, items: DialogCandidate[] }
export type DialogDiagnosis = {
  before: DialogList
  after: DialogList
  at: number
  mismatch?: string
}
export type TabStats = {
  recovered: number
  opened: number
  closed: number
  navigated: number
}
export type EdgeState = {
  connected: boolean
  managed: boolean
  total: number
  tabs: Tab[]
  skipped: Record<string, number>
  stats?: TabStats
  bound?: Pair
  probe?: Probe
  diagnosis?: DialogDiagnosis
  notice?: string
  error?: string
}
type Action = 'launch' | 'connect' | 'refresh' | 'focus' | 'new' | 'bind' | 'unbind' | 'disconnect' | 'probe' | 'diagnose'
type Run = (action: Action, body?: Record<string, string | number | boolean>) => void
const empty = { before: '', after: '' }
const sides = { before: '旧版', after: '新版' }
const unavailable = '无法读取 Edge 连接状态，请重试。'
const diagnosisTags = new Set(['section', 'article', 'dialog', 'div', 'main', 'iframe', 'table', 'aside', 'form', 'span', 'button'])
const diagnosisReasons = new Set(['dialog[open]', 'role=dialog', 'role=alertdialog', 'aria-modal=true'])
const safeTag = (tag: string) => diagnosisTags.has(tag) ? tag : '其他元素'
const safeReason = (reason: string) => diagnosisReasons.has(reason) ? reason : '标准弹窗'

function post(action: Action | 'cancel', body = {}) {
  return fetch('/api/edge/' + action, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  })
}

async function request(action?: Action, body = {}): Promise<EdgeState> {
  const response = await (action ? post(action, body) : fetch('/api/edge'))
  if (!response.ok && response.status !== 409) throw new Error()
  return response.json()
}

// Keep a pending choice across reordering, never across a lost identity.
export function reconcile(previous: Pair, state: EdgeState, wasBound: boolean): Pair {
  if (state.bound) return state.bound
  if (wasBound || !state.connected) return empty
  const live = new Set(state.tabs.map(t => t.key))
  return {
    before: live.has(previous.before) ? previous.before : '',
    after: live.has(previous.after) ? previous.after : '',
  }
}

function Connection({ run, busy }: { run: Run, busy: string }) {
  const [port, setPort] = useState('')
  const [confirmed, confirm] = useState(false)
  const valid = /^[0-9]{1,5}$/.test(port) && +port > 0 && +port <= 65535
  return <>
    <div className="connect-edge">
      <svg viewBox="0 0 152 98" width="144" fill="none" aria-hidden="true">
        <rect x="20" y="4" width="128" height="75" rx="7" fill="#e5f4f1" stroke="#139684"/>
        <rect x="4" y="17" width="128" height="75" rx="7" fill="#fff" stroke="#5881d7"/>
        <path d="M5 40h126" stroke="#becfe9"/>
        <rect x="11" y="23" width="49" height="13" rx="3" fill="#dce7fd"/>
        <rect x="64" y="23" width="49" height="13" rx="3" fill="#d2eee9"/>
        <circle cx="18" cy="29.5" r="3" fill="#2355c3"/><circle cx="71" cy="29.5" r="3" fill="#139684"/>
        <path d="M17 54h64M17 65h101M17 76h86" stroke="#cfdbed" strokeWidth="5" strokeLinecap="round"/>
      </svg>
      <div>
        <h2>打开专用 Edge 窗口</h2>
        <p>在专用窗口中登录并打开新旧页面，再回到这里选择两个标签页。专用配置独立保存，退出工具时会关闭该窗口。</p>
        <button className="primary" disabled={!!busy} onClick={() => run('launch')}>
          {busy === 'launch' ? '正在启动…' : '打开专用 Edge'}
        </button>
      </div>
    </div>
    <details className="attach">
      <summary>连接已有的本机专用实例</summary>
      <p className="hint">仅连接 127.0.0.1。请使用获准的独立调试配置，断开时保留外部窗口。</p>
      <label><input type="checkbox" checked={confirmed} disabled={!!busy} onChange={e => confirm(e.target.checked)}/>
        已确认该专用实例仅监听本机，且获准连接</label>
      <div className="threshold">
        <label htmlFor="edge-port">调试端口</label>
        <input id="edge-port" inputMode="numeric" placeholder="9222" maxLength={5} disabled={!!busy}
          value={port} aria-invalid={!!port && !valid} onChange={e => setPort(e.target.value)}/>
        <button className="secondary" disabled={!!busy || !confirmed || !valid}
          onClick={() => run('connect', { port: +port, confirmed })}>
          {busy === 'connect' ? '正在连接…' : '连接'}
        </button>
        {port && !valid && <span className="warning">端口范围为 1 至 65535</span>}
      </div>
    </details>
  </>
}

export function TabList({ state, pair, select, busy, run, cancelProbe }: {
  state: EdgeState, pair: Pair, select: (value: Pair) => void, busy: boolean, run: Run
  cancelProbe?: () => void
}) {
  const { tabs, bound, probe } = state
  const stats = state.stats ?? { recovered: 0, opened: 0, closed: 0, navigated: 0 }
  const ready = pair.before && pair.after && pair.before !== pair.after
  return <>
    <div className="actions edge-tools">
      <h2>可选标签页　{tabs.length} / {state.total}</h2>
      <div>
        <button className="secondary" disabled={busy} onClick={() => run('new')}>新建空白页</button>
        <button className="secondary" disabled={busy} onClick={() => run('refresh')}>刷新列表</button>
      </div>
    </div>
    <p className="hint">可在专用窗口手动新建标签页。页面同名或同址时，点击「置前」核对。刷新列表不会重载网页。</p>
    {tabs.length > 0 ? <table className="tabs">
      <thead><tr><th>页面与来源</th><th>旧版</th><th>新版</th><th aria-label="核对页面"/></tr></thead>
      <tbody>{tabs.map(tab =>
        <tr key={tab.key}>
          <td><span className="tab-number">#{tab.number}</span>
            <div><strong>{tab.title}</strong><code>{tab.origin}</code></div></td>
          {(['before', 'after'] as const).map(side => {
            const selected = pair[side] === tab.key
            const other = side === 'before' ? pair.after : pair.before
            return <td key={side} className={selected ? 'picked ' + side : ''}>
              <label><input type="radio" name={side} aria-label={'将标签 ' + tab.number + ' 选为' + sides[side]}
                disabled={busy || !!bound || other === tab.key} checked={selected}
                onChange={() => select({ ...pair, [side]: tab.key })}/></label>
            </td>
          })}
          <td><button disabled={busy} aria-label={'置前标签 ' + tab.number} onClick={() => run('focus', { key: tab.key })}>置前</button></td>
        </tr>)}</tbody>
    </table> : <p className="no-tabs">请在专用 Edge 中打开两个 HTTP(S) 业务页面并完成登录。</p>}
    <details className="diagnostic">
      <summary>标签页诊断</summary>
      <p>专用上下文共 {state.total} 个普通标签页，事件补回 {stats.recovered} 个，可选 {tabs.length} 个。编号按首次识别顺序分配。</p>
      <p>本次连接累计识别 {stats.opened} 个，关闭 {stats.closed} 个，主页面跳转 {stats.navigated} 次。</p>
      {Object.entries(state.skipped).map(([reason, count]) => <p key={reason}>{reason}　{count} 个</p>)}
    </details>
    <div className={probe ? 'selection has-probe' : 'selection'}>
      {state.notice && <p role="status" className="warning">{state.notice}</p>}
      <div className="actions">
        <div className="pair">
          {(['before', 'after'] as const).map(side => {
            const tab = tabs.find(t => t.key === pair[side])
            return <strong key={side}>{sides[side]} {tab ? '#' + tab.number : '待选择'}</strong>
          })}
          {!bound && <button disabled={busy || (!pair.before && !pair.after)}
            onClick={() => select({ before: pair.after, after: pair.before })}>交换</button>}
        </div>
        {bound ? <div className="probe-tools">
          <button className="secondary" disabled={busy} onClick={() => run('unbind')}>解除绑定</button>
          {cancelProbe ? <button className="secondary" onClick={cancelProbe}>取消探测</button> : <>
            <button className="secondary" disabled={busy} onClick={() => run('diagnose', bound)}>弹窗诊断</button>
            <button className="primary" disabled={busy} onClick={() => run('probe', bound)}>{probe ? '重新探测' : '探测页面'}</button>
          </>}
        </div>
          : <button className="primary" disabled={busy || !ready} onClick={() => run('bind', pair)}>绑定标签页</button>}
      </div>
      <p className="hint" role="status">{cancelProbe ? '正在探测已绑定页面和框架…' : bound
        ? '已绑定。探测将只读检查两侧主页面和同源框架，额外来源需确认。不会滚动或截图。'
        : '每侧各选一个不同的标签页。绑定仅核对页面身份，不会截图。'}</p>
    </div>
    {bound && probe && !cancelProbe && <ProbeResult report={probe} busy={busy}
      approve={() => run('probe', { ...bound, key: probe.token!, confirmed: true })}/>}
  </>
}

export function DiagnosisPanel({ diagnosis, busy, manual, close }: {
  diagnosis: DialogDiagnosis, busy: boolean, manual: () => void, close: () => void
}) {
  const mismatch = diagnosis.mismatch || ''
  return <section className={mismatch ? 'dialog-diagnosis' : 'dialog-diagnosis passed'}
    aria-label="弹窗诊断结果" role="region">
    <h2>{mismatch ? '弹窗检查未通过' : '弹窗诊断完成'}</h2>
    {mismatch && <p className="warning" role="alert">{mismatch}</p>}
    <div className="diagnosis-sides">
      {(['before', 'after'] as const).map(side => {
        const list = diagnosis[side]
        const shown = list.items.slice(0, 5)
        return <div key={side} className={side}>
          <h3><i className="dot"/>{sides[side]} · 主文档</h3>
          <p className="diagnosis-count">{list.count ? `识别到 ${list.count} 个弹窗` : '未识别到标准弹窗'}</p>
          {shown.map((item, index) => <p key={index} className="diagnosis-item">
            <code>{safeTag(item.tag)}</code> · {safeReason(item.reason)} · {item.width} × {item.height}
            {' '}· 直接包含框架 {item.frames} 个 · {item.hasTitle ? '有标题' : '未提供标题'}
          </p>)}
          {list.count > shown.length && <p className="hint">仅列出前 5 个</p>}
        </div>
      })}
    </div>
    <p className="hint">自动识别只检查主文档的可见标准弹窗。普通 div 可能漏识别，嵌套弹窗只计最内层。标题仅显示是否存在，不展示正文；诊断不会截图。</p>
    <div className="actions diagnosis-actions">
      <button className="primary" disabled={busy} onClick={manual}>切换到手动点选</button>
      <button className="secondary" disabled={busy} onClick={close}>关闭</button>
    </div>
  </section>
}

export function Edge({ imported }: { imported?: SceneImport } = {}) {
  const [state, setState] = useState<EdgeState>()
  const [pair, select] = useState<Pair>(empty)
  const [busy, setBusy] = useState('')
  const [failed, setFailed] = useState(false)
  const [scope, setScope] = useState<Scope>()
  const [dismissed, setDismissed] = useState<number>()
  const capture = useCapture()
  const running = !!capture.task?.running
  const checkingTask = !capture.task && !capture.error
  const preview = !!capture.task?.preview
  const locked = !!busy || capture.busy || running || preview
  const diagnosis = state?.diagnosis
  const showDiagnosis = !!diagnosis && diagnosis.at !== dismissed
  const syncImport = imported?.sync

  useEffect(() => {
    // A confirmed capture consumes the staged file config on the server.
    if (capture.task?.running) syncImport?.(capture.task.import)
  }, [capture.task?.running, capture.task?.import, syncImport])

  function apply(next: EdgeState) {
    select(prev => reconcile(prev, next, !!state?.bound))
    setState(next)
    setFailed(false)
  }

  useEffect(() => {
    // Drop the previous review during capture. Re-read the actual binding
    // before enabling a manual confirmation or starting another live task.
    if (running) {
      setState(undefined)
      select(empty)
      setFailed(false)
      return
    }
    if (checkingTask || capture.busy || busy || failed || (state && !state.connected)) return
    let active = true
    const timer = setTimeout(async () => {
      try {
        const next = await request()
        if (active) apply(next)
      } catch {
        if (active) setFailed(true)
      }
    }, state ? 2000 : 0)
    return () => { active = false; clearTimeout(timer) }
  }, [state, busy, failed, running, checkingTask, capture.busy])

  const run: Run = async (action, body) => {
    setBusy(action)
    try { apply(await request(action, body)) }
    catch { setFailed(true) }
    finally { setBusy('') }
  }

  return <>
    <header>
      <h1>Edge 标签页</h1>
      {(busy === 'launch' || busy === 'connect') &&
        <button className="secondary" onClick={() => post('cancel').catch(() => setFailed(true))}>取消连接</button>}
      {state?.connected && <div className="connection-status">
        <span><i className="dot"/>{state.managed ? '专用窗口' : '外部实例'}已连接</span>
        <button className="secondary" disabled={locked} onClick={() => run('disconnect')}>
          {state.managed ? '关闭专用 Edge' : '断开连接'}
        </button>
      </div>}
    </header>
    {failed ? <p role="alert" className="warning">{unavailable}
      <button onClick={() => { setState(undefined); select(empty); setFailed(false) }}>重试</button></p>
      : !running && !preview && (!state ? <p className="hint" role="status">正在读取连接状态…</p> : <>
        {state.error && <p className="warning" role="alert">{state.error}</p>}
        {state.connected
          ? <>
            <TabList state={state} pair={pair} select={select} busy={locked} run={run}
              cancelProbe={busy === 'probe' ? () => post('cancel').catch(() => setFailed(true)) : undefined}/>
            {showDiagnosis && diagnosis && <DiagnosisPanel diagnosis={diagnosis} busy={locked}
              manual={() => { setScope('manual'); setDismissed(diagnosis.at) }}
              close={() => setDismissed(diagnosis.at)}/>}
          </>
          : <Connection run={run} busy={busy || (locked ? 'capture' : '')}/>}
      </>)}
    {capture.task && <CaptureWorkspace task={capture.task} busy={capture.busy || !!busy} change={capture.change}
      checking={!state && !failed} access={failed || busy ? undefined : captureAccess(state)}
      scope={scope ?? capture.task.scope ?? 'auto'} onScope={setScope}
      diagnosis={showDiagnosis ? diagnosis : undefined} sceneImport={imported}/>}
    {capture.error && <p role="alert" className="warning">{capture.error}
      <button disabled={capture.busy} onClick={() => capture.change()}>刷新任务状态</button></p>}
  </>
}
