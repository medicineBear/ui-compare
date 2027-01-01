import { useState } from 'react'

export type OutputState = {
  outputWarning?: string
  openWarning?: string
}
export type OutputAction = 'output' | 'default' | 'folder'
export type OutputDraft = { runName: string, autoOpen: boolean }

// Capture and pairing are mounted one at a time. Only the parent directory
// persists across app launches, never a run name or this session's checkbox.
let sessionAutoOpen = true

export function useOutputDraft() {
  const [runName, setName] = useState('')
  const [autoOpen, setAuto] = useState(sessionAutoOpen)
  return {
    draft: { runName, autoOpen }, setName,
    setAutoOpen(checked: boolean) {
      sessionAutoOpen = checked
      setAuto(checked)
    },
  }
}

export function OutputSettings({ task, output, disabled, change, settings }: {
  task: OutputState, output?: string, disabled: boolean, change: (action: OutputAction) => void,
  settings: ReturnType<typeof useOutputDraft>
}) {
  const { draft, setName, setAutoOpen } = settings
  return <>
    <div className="option"><strong>保存目录</strong>
      <div className="output-settings">
        <button className="picker" aria-label="选择报告保存目录" disabled={disabled} onClick={() => change('output')}>
          {output && <span className="selected">{output}</span>}
          <span>选择目录</span>
        </button>
        <button className="secondary" disabled={disabled} onClick={() => change('default')}>恢复默认</button>
        <button className="secondary" disabled={disabled || !output} onClick={() => change('folder')}>报告目录</button>
      </div>
    </div>
    {task.outputWarning && <p className="warning" role="alert">{task.outputWarning}</p>}
    <div className="option">
      <label htmlFor="run-name">目录名称</label>
      <div className="output-settings">
        <input id="run-name" type="text" disabled={disabled} value={draft.runName} autoComplete="off"
          placeholder="留空自动命名（时间戳和随机后缀）" onChange={e => setName(e.target.value)}/>
        <label><input type="checkbox" checked={draft.autoOpen} disabled={disabled}
          onChange={e => setAutoOpen(e.target.checked)}/>自动打开报告</label>
      </div>
    </div>
    <p className="hint">仅填写一级目录名，留空自动命名。名称会写入任务记录，请避免敏感信息。</p>
  </>
}
