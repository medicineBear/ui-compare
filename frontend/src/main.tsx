import { createRoot } from 'react-dom/client'
import { App, type Scenario } from './preview'
import './styles.css'

const root = createRoot(document.getElementById('root')!)
async function load() {
  root.render(<p className="message" role="status">正在读取本地场景…</p>)
  try {
    const response = await fetch('/api/scenarios')
    if (!response.ok) throw new Error()
    const list: Scenario[] = await response.json()
    if (!Array.isArray(list) || !list.length) throw new Error()
    root.render(<App list={list}/>)
  } catch {
    root.render(<div className="message" role="alert">
      <p>无法读取内置场景，请检查应用资源是否完整。</p>
      <button onClick={load}>重新读取</button>
    </div>)
  }
}
void load()
