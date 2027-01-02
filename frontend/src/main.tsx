import { createRoot } from 'react-dom/client'
import { App } from './preview'
import './styles.css'

const root = createRoot(document.getElementById('root')!)
async function load() {
  root.render(<p className="message" role="status">正在读取本地配置…</p>)
  try {
    const response = await fetch('/api/scenarios')
    if (!response.ok) throw new Error()
    const list: unknown = await response.json()
    // 内置演示场景已移除，空数组是合法响应；仍需确认列表结构以兼容旧资源。
    if (!Array.isArray(list)) throw new Error()
    root.render(<App list={list}/>)
  } catch {
    root.render(<div className="message" role="alert">
      <p>无法读取应用配置，请检查应用资源是否完整。</p>
      <button onClick={load}>重新读取</button>
    </div>)
  }
}
void load()
