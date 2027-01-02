import { useEffect, useRef, useState } from 'react'
import type { DialogDiagnosis, EdgeState } from './edge'
import { defaultMasks, MaskSettings, type MaskOptions } from './masks'
import { Outcome } from './offline'
import { OutputSettings, useOutputDraft, type OutputAction, type OutputState } from './output'
import { ImportedScene, type ImportSummary, type SceneImport } from './scene'
import './capture.css'

const scopes = { auto: '自动识别', page: '整页', dialog: '仅当前弹窗', manual: '手动点选' }
const hints = {
  auto: '优先采集两侧对应的弹窗。均未打开弹窗时采集整页。',
  page: '请先关闭两侧弹窗。整页采集会检查页面内的滚动区域。',
  dialog: '请在两侧打开要对比的弹窗，并关闭其他弹窗。',
  manual: '请在 Edge 依次点选旧版和新版的弹窗外框。Tab / Shift+Tab 切换层级，单击选中，Esc 取消。预览后再确认采集。',
}
const sides = { before: '旧版', after: '新版' }
export type Scope = keyof typeof scopes
type Side = keyof typeof sides
type Access = { before: string, after: string, review: string }
type Draft = { scope: Scope, threshold: string, masks: MaskOptions, confirmed: boolean }
type Selection = {
  revision: number
  tag?: string
  size: readonly [number, number]
  bounds: readonly [number, number, number, number]
  visibleSize: readonly [number, number]
  frames: number
  regions: number
}
type Preview = {
  revision: number
  at: number
  review: string
  before: Selection
  after: Selection
  warnings: string[]
  note?: string
}
export type CaptureState = OutputState & {
  scope: Scope
  threshold: number
  output?: string
  destination?: string
  running: boolean
  progress: { stage: string, percent: number }
  preview?: Preview
  error?: string
  result?: Parameters<typeof Outcome>[0]['result']
  import?: ImportSummary
}

type Action = OutputAction | 'run' | 'repick' | 'confirm' | 'discard' | 'cancel' | 'open'
type Change = (action: Action, body?: object) => void
const endpoint = '/api/capture'

export function captureAccess(state?: EdgeState): Access | undefined {
  const probe = state?.probe
  if (!state?.connected || !state.bound || !probe?.review || probe.token || probe.blocked) return
  return { before: state.bound.before, after: state.bound.after, review: probe.review }
}

const validThreshold = (text: string) => /^\d{1,3}$/.test(text) && +text <= 255

export function captureInput(access: Access | undefined, draft: Draft) {
  if (!access || !draft.confirmed || !validThreshold(draft.threshold)) return
  return { ...access, confirmed: true, scope: draft.scope, threshold: +draft.threshold,
    ignoreTime: draft.masks.ignoreTime, defaultMasks: !!draft.masks.defaultMasks, valueMasks: draft.masks.valueMasks }
}

// Imported files carry scope and mask settings from the validated Config.
// Only the desktop-owned threshold and output fields are sent separately.
export function captureImportInput(access: Access | undefined, revision: number | undefined, draft: Draft) {
  if (!access || !draft.confirmed || !validThreshold(draft.threshold) || !revision) return
  return { ...access, confirmed: true, threshold: +draft.threshold, importRevision: revision }
}

async function request(action?: Action, body = {}): Promise<CaptureState> {
  const response = await (action ? fetch(endpoint + '/' + action, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  }) : fetch(endpoint))
  if (!response.ok) {
    if (response.status === 400 || response.status === 409) throw new Error((await response.text()).trim())
    throw new Error('无法处理采集请求，请刷新任务状态。')
  }
  return response.json()
}

// The Edge manager can be occupied for the full capture. Read progress and
// send cancellation through the separate task endpoint, even after a reload.
export function useCapture() {
  const [task, setTask] = useState<CaptureState>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const generation = useRef(0)
  useEffect(() => {
    if (busy || error || (task && !task.running)) return
    let active = true
    const current = generation.current
    const timer = setTimeout(async () => {
      try {
        const next = await request()
        if (active && current === generation.current) setTask(next)
      } catch {
        if (active && current === generation.current) setError('无法读取采集进度，请刷新任务状态。')
      }
    }, task ? 300 : 0)
    return () => { active = false; clearTimeout(timer) }
  }, [task, busy, error])

  async function change(action?: Action, body?: object) {
    generation.current++
    setBusy(true)
    setError('')
    try {
      setTask(await request(action, body))
    } catch (e) {
      setError(e instanceof Error ? e.message : '无法处理采集请求。')
    } finally {
      setBusy(false)
    }
  }
  return { task, busy, error, change }
}

function PreviewCheck({ preview, current, checking, busy, change }: {
  preview: Preview, current: boolean, checking?: boolean, busy: boolean, change: Change
}) {
  const [images, setImages] = useState<Partial<Record<Side, 'ready' | 'failed'>>>({})
  const { revision, before, after } = preview
  const ready = current && images.before === 'ready' && images.after === 'ready'
  const width = Math.max(before.size[0], after.size[0])
  const height = Math.max(before.size[1], after.size[1])
  const warnings = preview.warnings ?? []
  return <div className="capture-preview">
    <div className="actions">
      <h2>核对两侧选区</h2>
      <time dateTime={new Date(preview.at).toISOString()}>{new Date(preview.at).toLocaleTimeString('zh-CN')}</time>
    </div>
    {checking ? <p role="status" className="hint">正在核对标签页和探测结果…</p>
      : !current ? <p role="alert" className="warning">无法核对原绑定或页面已变化，请放弃预览并重新探测。</p> : <>
      <p className="hint">仅预览当前可见部分。请核对两侧是否为同一业务区域，确认后才会滚动采集。</p>
      {preview.note && <p role="status">{preview.note}</p>}
      {warnings.length > 0 && <div role="alert" className="capture-warnings">
        {warnings.map((warning, i) => <p key={i}>{warning}</p>)}
      </div>}
      <div className="sides">
        {(Object.keys(sides) as Side[]).map(side => {
          const item = preview[side]
          const visible = item.visibleSize[0]
          const imageWidth = 'min(' + (100 * visible / width) + '%, ' + (visible * Math.min(1, 200 / height)) + 'px)'
          return <section key={side} className={side}>
            <div className="actions">
              <h3><i className="dot"/>{sides[side] + ' #' + item.revision}</h3>
              <button className="secondary" disabled={busy} onClick={() => change('repick', { revision, side })}>重选{sides[side]}</button>
            </div>
            <div className="capture-thumb">
              {images[side] === 'failed' ? <span role="alert">无法读取预览，请重选。</span> :
                <img alt={sides[side] + '选区脱敏预览'} src={endpoint + '/preview/' + side + '?revision=' + revision}
                  style={{ width: imageWidth }}
                  onLoad={() => setImages(prev => ({ ...prev, [side]: 'ready' }))}
                  onError={() => setImages(prev => ({ ...prev, [side]: 'failed' }))}/>}
            </div>
            <p>{item.tag && <code>{item.tag} · </code>}{item.size.join(' × ')}　可见 {item.visibleSize.join(' × ')}</p>
            <p>框架 {item.frames} 个　可采集滚动区域 {item.regions} 个</p>
          </section>
        })}
      </div>
    </>}
    <div className="actions capture-actions">
      <button className="secondary" disabled={busy} onClick={() => change('discard', { revision })}>放弃预览</button>
      {current && !checking && <button className="primary" disabled={busy || !ready} onClick={() => change('confirm', { revision })}>
        {warnings.length ? '仍然继续采集' : '确认并采集'}
      </button>}
    </div>
  </div>
}

export function CaptureWorkspace({ task, access, busy, checking, change, scope: controlledScope, onScope, diagnosis, sceneImport }: {
  task: CaptureState, access?: Access, busy: boolean, checking?: boolean, change: Change,
  scope?: Scope, onScope?: (scope: Scope) => void, diagnosis?: DialogDiagnosis, sceneImport?: SceneImport
}) {
  const [ownScope, setOwnScope] = useState<Scope>(task.scope || 'auto')
  const scope = controlledScope ?? ownScope
  const chooseScope = (next: Scope) => {
    if (controlledScope === undefined) setOwnScope(next)
    onScope?.(next)
  }
  const [threshold, setThreshold] = useState(String(task.threshold))
  const [masks, setMasks] = useState(defaultMasks)
  const [review, setReview] = useState('')
  const settings = useOutputDraft()
  const confirmed = !!access && access.review === review
  const imported = sceneImport?.scene
  const importedRevision = imported?.revision
  useEffect(() => { setReview('') }, [importedRevision])
  const input = imported
    ? captureImportInput(access, imported.revision, { scope, threshold, masks, confirmed })
    : captureInput(access, { scope, threshold, masks, confirmed })
  const valid = validThreshold(threshold)
  const { running, preview, result } = task
  if (running) return <div className="capture-progress">
    <div className="actions">
      <h2>现场采集</h2>
      <button className="secondary" disabled={busy} onClick={() => change('cancel')}>取消任务</button>
    </div>
    <p role="status">{task.progress.stage || '正在准备…'}</p>
    <div className="running">
      <progress aria-label="采集进度" max={100} value={task.progress.percent}/>{task.progress.percent}%
    </div>
    <p className="hint">除按提示点选外，请暂时不要操作 Edge。取消后请等待工具恢复页面位置。</p>
  </div>

  return <>
    {task.error && task.error !== diagnosis?.mismatch && <p className="warning" role="alert">{task.error}</p>}
    {preview && task.destination && <p className="hint">保存到 <code>{task.destination}</code></p>}
    {preview ? <PreviewCheck key={preview.revision} preview={preview} current={!!access && preview.review === access.review}
      checking={checking} busy={busy} change={change}/> : <>
      <div className="capture-settings">
        {imported && !access && <>
          <ImportedScene {...sceneImport!} showPick={false} showParams={false}/>
          <p role="status" className="hint">请先完成连接、绑定、页面探测和来源授权，并确认两侧显示环境一致后再采集导入的配置文件。</p>
        </>}
        {access && imported && <>
          <ImportedScene {...sceneImport!} showPick={false} showParams={false}/>
          <p className="hint">按导入配置执行采集范围、状态、区域、弹窗定位和遮挡；下方差异阈值与保存位置仍可调整。</p>
          <div className="option">
            <label htmlFor="capture-threshold">差异阈值</label>
            <div className="threshold">
              <input type="number" id="capture-threshold" min={0} max={255} disabled={busy} value={threshold}
                aria-invalid={!valid} onChange={e => setThreshold(e.target.value)}/>
              <span className={valid ? '' : 'warning'}>{valid ? '任一 RGB 通道差值超过此值时计为变化' : '请输入 0 到 255 之间的整数'}</span>
            </div>
          </div>
        </>}
        {access && !imported && <>
          <div className="actions capture-scope">
            <h2>采集范围</h2>
            <div className="switch" role="group" aria-label="采集范围">
              {(Object.keys(scopes) as Scope[]).map(key =>
                <button key={key} disabled={busy} aria-pressed={scope === key} onClick={() => chooseScope(key)}>{scopes[key]}</button>)}
            </div>
          </div>
          <p className="hint">{hints[scope]}</p>
          <div className="option"><strong>遮挡设置</strong>
            <MaskSettings value={masks} disabled={busy} onChange={setMasks}/>
          </div>
          <div className="option">
            <label htmlFor="capture-threshold">差异阈值</label>
            <div className="threshold">
              <input type="number" id="capture-threshold" min={0} max={255} disabled={busy} value={threshold}
                aria-invalid={!valid} onChange={e => setThreshold(e.target.value)}/>
              <span className={valid ? '' : 'warning'}>{valid ? '任一 RGB 通道差值超过此值时计为变化' : '请输入 0 到 255 之间的整数'}</span>
            </div>
          </div>
        </>}
        <OutputSettings task={task} output={task.output} disabled={busy} change={change} settings={settings}/>
        {access && <>
          <p className="hint">{imported
            ? '导入配置将按其中的默认遮挡开关、时间模式、自定义规则和强制锚点执行；可见密码框或验证码输入框始终阻止采集。采集会自动滚动并尝试恢复位置。'
            : '默认不自动遮挡输入控件和隐私元素，可在遮挡设置中开启。可见密码框或验证码输入框仍会阻止采集；其他业务文字可能保存在本机报告中。采集会自动滚动并尝试恢复位置。'}</p>
          <div className="actions capture-actions">
            <label><input type="checkbox" disabled={busy} checked={confirmed}
              onChange={e => setReview(e.target.checked ? access.review : '')}/>
              我已核对两侧业务记录，并获准采集上述页面和框架</label>
            <button className="primary" disabled={busy || !input || !task.output}
              onClick={() => { if (input) { setReview(''); change('run', { ...input, ...settings.draft }) } }}>
              {scope === 'manual' ? '开始点选' : '开始采集'}
            </button>
          </div>
        </>}
      </div>
      {result && <div className="capture-result">
        <h2>上次采集结果 · {scopes[task.scope]}</h2>
        <Outcome result={result} disabled={busy} open={() => change('open')}/>
        {task.openWarning && <p className="warning" role="alert">{task.openWarning}</p>}
        {result.comparisonStatus === 'review' && <p className="hint">可在侧栏「手动配对」选择新报告所在的任务目录，复核单侧截图。</p>}
      </div>}
    </>}
  </>
}
