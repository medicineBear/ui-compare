import { useState } from 'react'

type Region = {
  kind: 'document' | 'element'
  axes: 'x' | 'y' | 'xy'
  viewport: [number, number]
  extent: [number, number]
  insets: [number, number, number, number]
  visible: boolean
  virtual: boolean
}

const status = {
  ok: '已读取', approval: '待确认', hidden: '已隐藏', empty: '确认空白',
  blocked: '已阻止', loading: '加载中', unavailable: '无法读取',
}

type Frame = {
  depth: number
  source?: string
  kind?: string
  status: keyof typeof status
  reason?: string
  password?: boolean
  regions?: Region[]
  truncated?: boolean
}

type Display = { width: number, height: number, dpr: number, scale: number, language: string, dark: boolean }
type Page = { display?: Display, frames: Frame[] }
export type Probe = { before: Page, after: Page, at: number, token?: string, review?: string, blocked?: string }

function displayDifferences(a?: Display, b?: Display) {
  if (!a || !b) return '显示环境信息不完整'
  const fields = []
  if (a.width !== b.width || a.height !== b.height) fields.push('视口大小')
  if (a.dpr !== b.dpr) fields.push('设备像素比')
  if (a.scale !== b.scale) fields.push('页面缩放')
  if (a.language !== b.language) fields.push('浏览器语言')
  if (a.dark !== b.dark) fields.push('系统主题')
  return fields.length ? '两侧的' + fields.join('、') + '不一致，请调整后重新探测。' : ''
}

const directions = { x: '横向', y: '纵向', xy: '双向' }
const edges = ['左', '上', '右', '下']

function Regions({ items }: { items: Region[] }) {
  const visible = items.filter(item => item.visible).length
  return <details className="region-list">
    <summary>{visible} 个可见滚动区域{visible < items.length && '，另有 ' + (items.length - visible) + ' 个不可见'}</summary>
    {items.map((r, i) => <div key={i}>
      <strong>{r.kind === 'document' ? '整页' : '容器'} · {directions[r.axes]}
        {r.virtual && ' · 疑似虚拟滚动'}{!r.visible && ' · 不可见'}</strong>
      <p>可视 {r.viewport.join(' × ')}　内容 {r.extent.join(' × ')}</p>
      {r.insets.some(Boolean) && <p>固定边界　{r.insets.map((n, j) => n ? edges[j] + ' ' + n + ' px' : '').filter(Boolean).join(' · ')}</p>}
    </div>)}
  </details>
}

const name = (index: number) => index ? '框架 ' + index : '主页面'
const source = (f: Frame) => [f.kind, f.source].filter(Boolean).join(' · ')

function PageTree({ label, page }: { label: string, page: Page }) {
  const { frames, display: d } = page
  const regions = frames.reduce((sum, f) => sum + (f.regions?.filter(r => r.visible).length ?? 0), 0)
  return <section className="page-tree">
    <h3><i className="dot"/>{label}</h3>
    <p className="counts">{frames.length - 1} 个子框架 · {regions} 个可见滚动区域</p>
    {d && <p className="display">{d.width} × {d.height} · DPR {d.dpr} · 缩放 {Math.round(d.scale * 100)}% · {d.language} · {d.dark ? '深色' : '浅色'}</p>}
    {frames.map((f, i) => <div className="frame" key={i} style={{ marginLeft: Math.min(f.depth, 4) * 12 }}>
      <div className="frame-line">
        <strong>{i > 0 && <span aria-hidden="true">↳ </span>}{name(i)}{f.depth > 1 && <small> 第 {f.depth} 层</small>}</strong>
        <span className={'frame-status ' + f.status}>{status[f.status]}</span>
      </div>
      {source(f) && <code>{source(f)}</code>}
      {f.reason && f.status !== 'approval' && <p>{f.reason}</p>}
      {f.password && <p className="warning">检测到可见密码框，请核对登录状态。</p>}
      {f.truncated && <p className="warning">区域过多，仅展示部分结果。</p>}
      {!!f.regions?.length && <Regions items={f.regions}/>}
    </div>)}
  </section>
}

function Approval({ report, busy, approve }: { report: Probe, busy: boolean, approve: () => void }) {
  const [checked, setChecked] = useState(false)
  return <div className="approval-panel">
    <h3>以下框架尚未读取</h3>
    {([report.before, report.after]).map((page, side) => page.frames.map((f, i) =>
      f.status === 'approval' && <p key={i}>{side ? '新版' : '旧版'} · {name(i)}　<code>{source(f)}</code></p>))}
    <label><input type="checkbox" checked={checked} disabled={busy} onChange={e => setChecked(e.target.checked)}/>
      我已核对并获准在本次探测中读取上述框架</label>
    <button className="secondary" disabled={busy || !checked} onClick={approve}>确认来源并继续探测</button>
  </div>
}

export function ProbeResult({ report, busy, approve }: { report: Probe, busy: boolean, approve: () => void }) {
  const difference = displayDifferences(report.before.display, report.after.display)
  return <div className="probe-result">
    <div className="actions">
      <h2>页面探测结果</h2>
      <time dateTime={new Date(report.at).toISOString()}>{new Date(report.at).toLocaleTimeString('zh-CN')}</time>
    </div>
    <p className="hint">仅显示本次探测时的页面结构。已跳过隐藏和确认空白的框架，未读取的子树不展开。页面内容变化后请重新探测。</p>
    {difference && <p className="warning" role="status">{difference}</p>}
    {report.blocked && <p className="warning" role="alert">暂时无法采集。{report.blocked}</p>}
    {report.token && <Approval key={report.token} report={report} busy={busy} approve={approve}/>}
    <div className="sides">
      <PageTree label="旧版" page={report.before}/>
      <PageTree label="新版" page={report.after}/>
    </div>
  </div>
}
