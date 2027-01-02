import { useEffect, useState } from 'react'

const modes = { images: '图片对比', replay: '快照重放', demo: '模拟验证', pdf: 'PDF 对比' }
const fields = { before: '旧版图片', after: '新版图片', source: '原任务目录', output: '保存目录' }
const pdfFields = { before: '旧版 PDF', after: '新版 PDF' }
type Mode = keyof typeof modes
type Field = keyof typeof fields
type Summary = {
  status: 'partial' | 'complete'
  comparisonStatus: 'partial' | 'review' | 'complete'
  verdict: 'changed' | 'no_change' | 'unknown'
  report: string
  regions: number
  comparable: number
  changed: number
}
type Task = {
  paths: Partial<Record<Field, string>>
  mode: Mode
  threshold: number
  dpi: number
  missing: boolean
  running: boolean
  progress: { stage: string, percent: number }
  error?: string
  result?: Summary
}

export const DEFAULT_DPI = 144

export function validDpi(value: string) {
  return value !== '' && Number.isInteger(+value) && +value >= 20 && +value <= 600
}

function validThreshold(value: string) {
  return value !== '' && Number.isInteger(+value) && +value >= 0 && +value <= 255
}

export function readyToRun(mode: Mode, paths: Partial<Record<Field, string>>, threshold: string, dpi: string) {
  if (!validThreshold(threshold) || !paths.output) return false
  if (mode === 'demo') return true
  if (mode === 'pdf') return Boolean(paths.before && paths.after && validDpi(dpi))
  if (mode === 'images') return Boolean(paths.before && paths.after)
  return Boolean(paths.source)
}

async function request(action = ''): Promise<Task> {
  const response = await fetch('/api/offline' + action, { method: action ? 'POST' : 'GET' })
  if (!response.ok) throw new Error(await response.text())
  return response.json()
}

export function Outcome({ result, open, disabled, pdf = false }: {
  result: Summary, open: () => void, disabled: boolean, pdf?: boolean
}) {
  const verdicts = { changed: '发现差异', no_change: '可比范围内未发现差异', unknown: '结论待定' }
  return <div className="outcome" role="status">
    <div className="actions">
      <h2>{verdicts[result.verdict]}</h2>
      <button className="secondary" disabled={disabled} onClick={open}>打开报告</button>
    </div>
    {result.status === 'partial' && <p className="warning">部分完成，请在报告中检查未覆盖范围。</p>}
    {result.comparisonStatus === 'review' && <p className="warning">有单侧区域待复核。</p>}
    {pdf && <p className="hint">逐页按页号对比，页数不等会标为待复核。</p>}
    <p>{result.regions} 个区域{result.regions > 1 && '（按区域合计，可能重叠）'}　{result.comparable
      ? <>共同可比 {result.comparable.toLocaleString()} 像素　变化 {result.changed.toLocaleString()} 像素</>
      : '没有共同可比像素'}</p>
    <code>{result.report}</code>
  </div>
}

function Demo({ missing, toggle }: { missing: boolean, toggle: () => void }) {
  return <div className="simulation">
    <svg viewBox="0 0 128 96" width="112" aria-hidden="true">
      {Array.from({ length: 16 }, (_, i) =>
        <rect key={i} x={i % 4 * 32 + 1} y={Math.floor(i / 4) * 24 + 1} width="29" height="21" rx="2"
          fill={missing && i === 5 ? 'none' : '#c4d5f9'} stroke="#7196da"
          strokeDasharray={missing && i === 5 ? '3 3' : undefined}/>)}
      <rect x="6" y="28" width="9" height="6" rx="1" fill="#d71e3a"/>
    </svg>
    <div>
      <h2>固定表头下的订单正文</h2>
      <p>2,400 × 1,800 像素，每侧 16 块。新版有一处 40 × 20 的颜色变化。</p>
      <label><input type="checkbox" checked={missing} onChange={toggle}/>模拟新版第 2 行第 2 块缺失</label>
    </div>
  </div>
}

export function Offline({ initialMode = 'images' }: { initialMode?: Mode } = {}) {
  const [task, setTask] = useState<Task>()
  const [mode, setMode] = useState<Mode>(initialMode)
  const [threshold, setThreshold] = useState('12')
  const [dpi, setDpi] = useState(String(DEFAULT_DPI))
  const [missing, setMissing] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (busy || (task && !task.running)) return
    let active = true
    const timer = setTimeout(async () => {
      try {
        const current = await request()
        if (!active) return
        if (!task) {
          setMode(current.mode)
          setThreshold(String(current.threshold))
          setDpi(String(current.dpi || DEFAULT_DPI))
          setMissing(current.missing)
        }
        setTask(current)
        setError('')
      } catch {
        if (active) setError('无法读取任务进度，请重新连接。')
      }
    }, task ? 300 : 0)
    return () => { active = false; clearTimeout(timer) }
  }, [busy, task])

  async function action(path: string) {
    setBusy(true)
    setError('')
    try {
      const current = await request(path)
      if (!path) {
        setMode(current.mode)
        setThreshold(String(current.threshold))
        setDpi(String(current.dpi || DEFAULT_DPI))
        setMissing(current.missing)
      }
      setTask(current)
    } catch (e) {
      setError(e instanceof Error ? e.message : '操作失败，请重试。')
    } finally {
      setBusy(false)
    }
  }

  const paths = task?.paths ?? {}
  const locked = busy || !task || task.running
  const valid = validThreshold(threshold)
  const dpiValid = validDpi(dpi)
  const ready = readyToRun(mode, paths, threshold, dpi)
  const current = task?.mode === mode && task.threshold === +threshold && (mode !== 'demo' || task.missing === missing) &&
    (mode !== 'pdf' || task.dpi === +dpi)
  function picker(field: Field) {
    const image = field === 'before' || field === 'after'
    const pdf = mode === 'pdf' && image
    const label = pdf ? (field === 'before' ? pdfFields.before : pdfFields.after) : fields[field]
    const placeholder = pdf ? '选择' + label : image ? '选择 PNG 图片' : '选择文件夹'
    return <button className="picker" aria-label={'选择' + label} onClick={() => action('/pick?field=' + field + '&mode=' + mode)}>
      <span className={paths[field] ? 'selected' : ''}>{paths[field] || placeholder}</span>
      <svg viewBox="0 0 24 24" width="19" fill="none" stroke="currentColor" strokeWidth="1.7" aria-hidden="true">
        <path d="M3 19V5a1 1 0 0 1 1-1h5l3 3h8a1 1 0 0 1 1 1v11a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1Z"/>
        <path d="M3 10h18"/>
      </svg>
    </button>
  }
  return <>
    <header>
      <h1>离线对比</h1>
      <div className="switch" role="group" aria-label="对比方式">
        {(Object.keys(modes) as Mode[]).map(m =>
          <button key={m} disabled={locked} aria-pressed={mode === m} onClick={() => setMode(m)}>{modes[m]}</button>)}
      </div>
    </header>
    <fieldset disabled={locked}>
      {mode === 'images' && <>
        <p className="hint">仅选择已脱敏的 PNG 图片。对比时保留原始尺寸，单独标记布局变化。</p>
        <div className="sides">
          {(['before', 'after'] as const).map(side => <section key={side} className={side}>
            <h3><span className="dot"/>{fields[side]}</h3>{picker(side)}
          </section>)}
        </div>
      </>}
      {mode === 'replay' && <>
        <p className="hint">选择包含 before 和 after 的已脱敏任务目录。重放沿用原配对记录，请将新报告保存在原任务目录之外。</p>
        <div className="option"><strong>原任务目录</strong>{picker('source')}</div>
      </>}
      {mode === 'pdf' && <>
        <p className="hint">仅选择已脱敏的 PDF 文件（*.pdf）。逐页按页号对比，页数不等会标为待复核。</p>
        <div className="sides">
          {(['before', 'after'] as const).map(side => <section key={side} className={side}>
            <h3><span className="dot"/>{pdfFields[side]}</h3>{picker(side)}
          </section>)}
        </div>
      </>}
      {mode === 'demo' && <Demo missing={missing} toggle={() => setMissing(!missing)}/>}
      {mode === 'pdf' && <div className="option">
        <label htmlFor="dpi">渲染 DPI</label>
        <div className="threshold">
          <input id="dpi" type="number" min="20" max="600" value={dpi} aria-invalid={!dpiValid}
            onChange={e => setDpi(e.target.value)}/>
          <span className={dpiValid ? '' : 'warning'}>{dpiValid ? '范围 20 到 600，默认 144' : '请输入 20 到 600 之间的整数'}</span>
        </div>
      </div>}
      <div className="option">
        <label htmlFor="threshold">差异阈值</label>
        <div className="threshold">
          <input id="threshold" type="number" min="0" max="255" value={threshold} aria-invalid={!valid}
            onChange={e => setThreshold(e.target.value)}/>
          <span className={valid ? '' : 'warning'}>{valid ? '任一 RGB 通道差值超过此值时计为变化' : '请输入 0 到 255 之间的整数'}</span>
        </div>
      </div>
      <div className="option"><strong>保存目录</strong>{picker('output')}</div>
    </fieldset>
    <div className="actions">
      {task?.running ? <>
        <div className="running" role="status"><progress value={task.progress.percent} max={100}/>{task.progress.stage || '正在准备…'}</div>
        <button className="secondary" disabled={busy} onClick={() => action('/cancel')}>取消任务</button>
      </> : <>
        <span>每次对比都会新建任务文件夹。</span>
        <button className="primary" disabled={locked || !ready}
          onClick={() => action('/run?mode=' + mode + '&threshold=' + Number(threshold) + '&missing=' + missing +
            (mode === 'pdf' ? '&dpi=' + Number(dpi) : ''))}>
          {mode === 'demo' ? '运行模拟' : '开始对比'}
        </button>
      </>}
    </div>
    {error && <p className="warning" role="alert">{error} <button onClick={() => action('')}>重新连接</button></p>}
    {current && task.error && <p className="warning" role="alert">{task.error}</p>}
    {current && task.result && <Outcome result={task.result} open={() => action('/open')} disabled={busy} pdf={mode === 'pdf'}/>}
  </>
}
