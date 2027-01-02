import { useState } from 'react'
import { Offline } from './offline'
import { Edge } from './edge'
import { Pairing } from './pairing'
import { ImportedScene, useImportedScene } from './scene'

type Target = { frames?: string[], selector?: string }
type Region = Target & {
  key: string
  before?: Target
  after?: Target
  insets?: [number, number, number, number]
}
export type Scenario = {
  scenario: string
  before: string
  after: string
  regions?: Region[]
  allow: string[]
  state?: Target
  masks?: Target[]
  maxTiles?: number
  timeout?: number
}

const titles: Record<string, string> = {
  'orders-auto': '自动发现',
  'edge-nested-frame': '嵌套框架',
  'orders-001': '订单表格',
}

function Mark() {
  return <svg viewBox="0 0 32 32" width="30" height="30" fill="none" aria-hidden="true">
    <rect x="1" y="4" width="21" height="21" rx="6" fill="#2355cf"/>
    <rect x="10" y="8" width="21" height="21" rx="6" fill="#46b6aa"/>
    <path d="M10 14a6 6 0 016-6h6v11a6 6 0 01-6 6h-6z" fill="#133a85"/>
    <path d="M16 12v9" stroke="white" strokeWidth="2.25" strokeLinecap="round"/>
  </svg>
}

function Side({ side, data, region }: {
  side: 'before' | 'after', data: Scenario, region?: Region
}) {
  const rule = region?.[side] ?? region
  return <section className={side}>
    <h3><span className="dot"/>{side === 'before' ? '旧版' : '新版'}</h3>
    <code className="url">{data[side]}</code>
    {rule && <div className="path">
      <p>框架路径</p>
      <ol>
        {rule.frames?.length
          ? rule.frames.map((frame, i) => <li key={i}><code>{frame}</code></li>)
          : <li>主文档</li>}
        <li className="target"><code>{rule.selector}</code></li>
      </ol>
    </div>}
  </section>
}

function Rules({ data }: { data: Scenario }) {
  const region = data.regions?.[0]
  const edges = ['左', '上', '右', '下']
  return <>
    <div className="section-title">
      <h2>{region ? region.key : '页面范围'}</h2>
      <span>{region ? '指定区域' : '自动识别'}</span>
    </div>
    <div className="sides">
      <Side side="before" data={data} region={region}/>
      <Side side="after" data={data} region={region}/>
    </div>
    {!region && <p className="hint">此样例未指定选择器。采集时需要在两个页面中自动发现可滚动区域并配对。</p>}
    <h2 className="settings">采集规则</h2>
    <dl>
      {region?.insets && <div><dt>固定边界</dt><dd>
        {region.insets.map((size, i) => <span key={i}>{edges[i]} {size} px</span>)}
      </dd></div>}
      <div><dt>额外允许来源</dt><dd>{data.allow.length
        ? data.allow.map(origin => <code key={origin}>{origin}</code>) : '无'}</dd></div>
      {data.state && <div><dt>页面状态标记</dt><dd><code>{data.state.selector}</code></dd></div>}
      <div><dt>自定义遮挡</dt><dd>{data.masks?.length
        ? data.masks.map((item, i) => <code key={i}>{item.selector}</code>) : '无'}</dd></div>
      {data.maxTiles && <div><dt>单区域分块上限</dt><dd>{data.maxTiles} 块</dd></div>}
      {data.timeout && <div><dt>采集时限</dt><dd>{data.timeout} 秒</dd></div>}
    </dl>
  </>
}

export function App({ list }: { list: Scenario[] }) {
  const [data, select] = useState(list.find(s => s.scenario === 'orders-001') ?? list[0])
  const [json, setJSON] = useState(false)
  const [view, setView] = useState<'preview' | 'edge' | 'offline' | 'pairing'>('preview')
  const imported = useImportedScene()
  return <>
    <aside>
      <div className="brand"><Mark/>UI Compare</div>
      <nav aria-label="对比与场景">
        <button className="tool-link" aria-current={view === 'edge' ? 'page' : undefined} onClick={() => setView('edge')}>
          <svg viewBox="0 0 20 20" width="18" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6">
            <rect x="2" y="3" width="16" height="14" rx="2"/><path d="M2 8h16M9 3v5"/>
          </svg>
          <strong>Edge 标签页</strong>
        </button>
        <button className="tool-link" aria-current={view === 'offline' ? 'page' : undefined} onClick={() => setView('offline')}>
          <svg viewBox="0 0 20 20" width="18" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6">
            <path d="M10 1v18M7 4H3a1 1 0 0 0-1 1v10a1 1 0 0 0 1 1h4m6-12h4a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1h-4"/>
          </svg>
          <strong>离线对比</strong>
        </button>
        <button className="tool-link" aria-current={view === 'pairing' ? 'page' : undefined} onClick={() => setView('pairing')}>
          <svg viewBox="0 0 20 20" width="18" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6">
            <rect x="2" y="3" width="6" height="6" rx="1"/><rect x="12" y="11" width="6" height="6" rx="1"/>
            <path d="M5 9v3a2 2 0 0 0 2 2h5m3-3V8a2 2 0 0 0-2-2H8"/>
          </svg>
          <strong>手动配对</strong>
        </button>
        <h2>内置场景</h2>
        {list.map(s => <button key={s.scenario} aria-current={view === 'preview' && s === data ? 'page' : undefined}
            onClick={() => { void imported.clear(); setView('preview'); select(s) }}>
          <strong>{titles[s.scenario] ?? s.scenario}</strong>
          <code>{s.scenario}</code>
        </button>)}
        <h2>自定义场景</h2>
        <ImportedScene {...imported}/>
      </nav>
      <footer>本地处理，不上传文件<br/>不会访问样例中的网址</footer>
    </aside>
    {view === 'edge' ? <main className="edge"><Edge imported={imported}/></main> :
      view === 'pairing' ? <main className="pairing"><Pairing/></main> :
      view === 'offline' ? <main className="offline"><Offline/></main> : <main>
      <header>
        <h1>场景预览</h1>
        <div className="switch" role="group" aria-label="显示方式">
          <button aria-pressed={!json} onClick={() => setJSON(false)}>规则</button>
          <button aria-pressed={json} onClick={() => setJSON(true)}>JSON</button>
        </div>
      </header>
      <Preview key={data.scenario} data={data} json={json}/>
    </main>}
  </>
}

export function Preview({ data, json }: { data: Scenario, json: boolean }) {
  return json ? <pre>{JSON.stringify(data, null, 2)}</pre> : <Rules data={data}/>
}
