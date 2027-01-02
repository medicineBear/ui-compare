import { useState } from 'react'
import { Offline } from './offline'
import { Edge } from './edge'
import { Pairing } from './pairing'
import { ImportedScene, useImportedScene } from './scene'

function Mark() {
  return <svg viewBox="0 0 32 32" width="30" height="30" fill="none" aria-hidden="true">
    <rect x="1" y="4" width="21" height="21" rx="6" fill="#2355cf"/>
    <rect x="10" y="8" width="21" height="21" rx="6" fill="#46b6aa"/>
    <path d="M10 14a6 6 0 016-6h6v11a6 6 0 01-6 6h-6z" fill="#133a85"/>
    <path d="M16 12v9" stroke="white" strokeWidth="2.25" strokeLinecap="round"/>
  </svg>
}

export function App({ list }: { list?: unknown[] } = {}) {
  // 内置演示场景已移除；保留 list 参数以兼容旧入口传入的空列表。
  void list
  const [view, setView] = useState<'config' | 'edge' | 'offline' | 'pairing'>('config')
  const imported = useImportedScene()
  return <>
    <aside>
      <div className="brand"><Mark/>UI Compare</div>
      <nav aria-label="对比与配置文件">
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
        <h2>配置文件</h2>
        <button className="tool-link" aria-current={view === 'config' ? 'page' : undefined} onClick={() => setView('config')}>
          <svg viewBox="0 0 20 20" width="18" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.6">
            <path d="M5 2h7l4 4v12H5zM12 2v4h4M8 10h5M8 13h5"/>
          </svg>
          <strong>配置文件</strong>
          <code>{imported.scene ? imported.scene.scenario : '导入与参数说明'}</code>
        </button>
      </nav>
      <footer>本地处理，不上传文件<br/>不会访问配置文件中的网址</footer>
    </aside>
    {view === 'edge' ? <main className="edge"><Edge imported={imported}/></main> :
      view === 'pairing' ? <main className="pairing"><Pairing/></main> :
      view === 'offline' ? <main className="offline"><Offline/></main> : <main className="config">
      <header>
        <h1>配置文件</h1>
        <span className="badge">预设预览 · 脱敏摘要</span>
      </header>
      <p className="hint">桌面提供配置文件导入、脱敏预览、切换或清除以及参数说明；配置文件不会导航页面，也不会访问其中的网址。确认采集时按配置在已绑定并授权的 Edge 上执行。</p>
      <ImportedScene {...imported}/>
    </main>}
  </>
}
