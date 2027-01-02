import { useEffect, useRef, useState } from 'react'
import './masks.css'

const times = { off: '正常对比', seconds: '只忽略秒数', time: '忽略时分秒' }
type Mode = keyof typeof times
export type MaskOptions = {
  ignoreTime: Mode
  defaultMasks: boolean
  valueMasks: { dates: boolean, rules: string[] }
}
export const defaultMasks: MaskOptions = { ignoreTime: 'off', defaultMasks: false, valueMasks: { dates: false, rules: [] } }

type SettingsProps = { value: MaskOptions, onChange: (value: MaskOptions) => void, disabled?: boolean }
type Profiles = { names: string[], revision: string, profile?: MaskOptions }
type Action = 'list' | 'load' | 'check' | 'save' | 'replace' | 'rename' | 'delete'
const actions = { save: '另存为', replace: '覆盖保存', rename: '重命名', delete: '删除', load: '加载' }

async function request(action: Action, body = {}): Promise<Profiles> {
  const res = await fetch('/api/masks/' + action, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  })
  if (!res.ok) {
    if (res.status === 409) throw new Error((await res.text()).trim())
    throw new Error('无法处理遮挡设置，请检查规则长度后重试。')
  }
  return res.json()
}

function TimeMode({ value, onChange, disabled }: SettingsProps) {
  return <label className="mask-time">时间
    <select value={value.ignoreTime} disabled={disabled}
      onChange={e => onChange({ ...value, ignoreTime: e.target.value as Mode })}>
      {Object.entries(times).map(([mode, text]) => <option key={mode} value={mode}>{text}</option>)}
    </select>
  </label>
}

export function MaskSettings({ value, onChange, disabled }: SettingsProps) {
  const [opened, setOpened] = useState(false)
  const count = value.valueMasks.rules.length + Number(value.valueMasks.dates)
  return <div className="mask-settings">
    <TimeMode value={value} onChange={onChange} disabled={disabled}/>
    <label className="mask-default"><input type="checkbox" checked={!!value.defaultMasks} disabled={disabled}
      onChange={e => onChange({ ...value, defaultMasks: e.target.checked })}/> 默认遮挡敏感控件/隐私元素</label>
    <button type="button" className="secondary" disabled={disabled} aria-haspopup="dialog" onClick={() => setOpened(true)}>
      自定义遮挡{count ? '（' + count + '）' : ''}
    </button>
    {opened && <MaskEditor value={value} close={() => setOpened(false)}
      onChange={options => { onChange(options); setOpened(false) }}/>}
  </div>
}

export function MaskEditor({ value, onChange, close }: SettingsProps & { close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const [draft, setDraft] = useState(value)
  const [text, setText] = useState(value.valueMasks.rules.join('\n'))
  const [profiles, setProfiles] = useState<Profiles>()
  const [selected, setSelected] = useState('')
  const [name, setName] = useState('')
  const [confirm, setConfirm] = useState<keyof typeof actions>()
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState('')
  const [error, setError] = useState('')
  const [dirty, setDirty] = useState(false)

  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    let active = true
    request('list').then(res => {
      if (!active) return
      setProfiles(res)
      setSelected(res.names[0] ?? '')
    }).catch(() => {
      if (active) setError('无法读取本机方案，已停用方案管理。仍可临时应用规则。')
    })
    return () => { active = false; dialog.close() }
  }, [])

  function edit(next: MaskOptions) {
    setDraft(next)
    setDirty(true)
    setNotice('')
  }

  function fill(next: MaskOptions) {
    setDraft(next)
    setText(next.valueMasks.rules.join('\n'))
    setDirty(false)
  }

  async function perform(action: Exclude<Action, 'list'>) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const profile: MaskOptions = {
        ignoreTime: draft.ignoreTime,
        defaultMasks: !!draft.defaultMasks,
        valueMasks: { dates: draft.valueMasks.dates, rules: text.split(/\r?\n/).map(s => s.trim()).filter(Boolean) },
      }
      const changed = action === 'save' || action === 'rename'
      const target = changed ? name.trim() : selected
      const res = await request(action, {
        revision: profiles?.revision,
        name: action === 'save' ? target : selected,
        next: action === 'rename' ? target : undefined,
        profile: ['save', 'replace', 'check'].includes(action) ? profile : undefined,
      })
      if (action === 'check') {
        onChange(res.profile!)
        return
      }
      setProfiles({ names: res.names, revision: res.revision })
      setSelected(action === 'delete' ? (res.names[0] ?? '') : target)
      setConfirm(undefined)
      if (action === 'load') {
        fill(res.profile!)
        setNotice('已加载到编辑区。点击「应用」用于本次对比。')
      } else if (action === 'delete' || action === 'rename') {
        setNotice('已' + actions[action] + '本机方案，当前编辑内容保持不变。')
      } else {
        setDirty(false)
        setNotice('已保存到本机。点击「应用」用于本次对比。')
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : '无法处理遮挡设置，请重试。')
    } finally {
      setBusy(false)
    }
  }

  function ask(action: keyof typeof actions) {
    if (action === 'load' && !dirty) return void perform('load')
    setName(action === 'rename' ? selected : '')
    setNotice('')
    setError('')
    setConfirm(action)
  }

  const naming = confirm === 'save' || confirm === 'rename'
  const locked = busy || !!confirm
  return <dialog ref={ref} className="mask-editor" aria-labelledby="mask-title"
    onCancel={e => { e.preventDefault(); if (!busy) { if (confirm) setConfirm(undefined); else close() } }}>
    <div className="mask-heading">
      <h2 id="mask-title">自定义遮挡</h2>
      <button type="button" aria-label="关闭遮挡设置" disabled={busy} onClick={close}>×</button>
    </div>
    <p>仅用于已授权的页面和框架，两侧同时生效。默认不自动遮挡，可在下方开启敏感控件和隐私元素遮挡。</p>
    <fieldset disabled={locked} className="mask-config">
      <div className="mask-row">
        <TimeMode value={draft} onChange={edit}/>
        <label><input type="checkbox" checked={!!draft.defaultMasks}
          onChange={e => edit({ ...draft, defaultMasks: e.target.checked })}/> 默认遮挡敏感控件/隐私元素</label>
        <label><input type="checkbox" checked={draft.valueMasks.dates}
          onChange={e => edit({ ...draft, valueMasks: { ...draft.valueMasks, dates: e.target.checked } })}/> 忽略全部日期</label>
        <span className="mask-example" aria-label="时间遮挡示例">
          <span className={draft.valueMasks.dates ? 'covered' : ''}>2026-12-30</span>{' '}
          <span className={draft.ignoreTime === 'time' ? 'covered' : ''}>09:15:<span className={draft.ignoreTime === 'seconds' ? 'covered' : ''}>03</span></span>
        </span>
      </div>
      <label htmlFor="mask-rules"><strong>遮挡规则</strong>　每行一条，支持文字、class 和标签</label>
      <textarea id="mask-rules" value={text} rows={4} autoComplete="off" autoCapitalize="off" autoCorrect="off"
        spellCheck={false} placeholder={'流水号{编号}\nclass:order-row\ntag:iframe'}
        onChange={e => { setText(e.target.value); setDirty(true); setNotice('') }}/>
      <details className="mask-help">
        <summary>查看规则示例和适用范围</summary>
        <div><code>{'流水号{编号}'}</code>遮挡流水号后的 AB-123 等含数字的编号</div>
        <div><code>{'SO-{数字}'}</code>遮挡 SO- 后连续的数字</div>
        <div><code>{'业务日{日期}'}</code>遮挡该字段的年、月、日</div>
        <div><code>{'{列}订单号'}</code>遮挡简单表格中该列的数据文字，保留表头</div>
        <div><code>{'class:order-row'}</code>遮挡所有 class 含该名称的元素矩形，遍历开放 Shadow DOM</div>
        <div><code>{'tag:iframe'}</code>遮挡指定标签的元素矩形，如 input、select、button、textarea、iframe</div>
        <p>也可填写固定文字，区分大小写。class 与 tag 名称仅用字母、数字、连字符和下划线，不做 CSS 选择器、伪类、后代组合或脚本求值；class 名区分大小写，标签名不区分大小写。规则未命中不会中止采集，请核对报告中的命中编号和灰色区域。默认遮挡开关默认关闭，开启后才额外遮挡敏感控件和带 data-private 的元素；检测到可见密码框或验证码输入框时仍会停止采集。图片、画布、跨节点文字和合并表格可能无法识别。</p>
      </details>
      <div className="mask-save">
        <label htmlFor="mask-names"><strong>本机方案</strong></label>
        <select id="mask-names" disabled={!profiles?.names.length} value={selected} onChange={e => setSelected(e.target.value)}>
          {!profiles?.names.length && <option value="">暂未选择方案</option>}
          {profiles?.names.map(n => <option key={n}>{n}</option>)}
        </select>
        <button type="button" className="secondary" disabled={!selected} onClick={() => ask('load')}>加载</button>
        <button type="button" disabled={!selected} onClick={() => ask('rename')}>重命名</button>
        <button type="button" disabled={!selected} onClick={() => ask('delete')}>删除</button>
      </div>
      <p>保存会将方案名和规则以明文写入当前用户目录。临时使用可直接点击「应用」。</p>
      <div className="mask-row">
        <button type="button" className="secondary" disabled={!profiles} onClick={() => ask('save')}>另存为</button>
        <button type="button" className="secondary" disabled={!selected} onClick={() => ask('replace')}>覆盖保存</button>
      </div>
    </fieldset>
    {confirm && <div className="mask-confirm">
      {naming ? <label>方案名
        <input type="text" value={name} autoComplete="off" disabled={busy} placeholder="1 至 64 个字符"
          onChange={e => setName(e.target.value)}/>
      </label> : <span>{confirm === 'load' ? '加载将替换尚未保存的编辑内容。' :
        '确定' + (confirm === 'replace' ? '覆盖' : '删除') + '本机方案「' + selected + '」？'}</span>}
      <button type="button" disabled={busy} onClick={() => { setError(''); setConfirm(undefined) }}>返回</button>
      <button type="button" className="secondary" disabled={busy || (naming && !name.trim())} onClick={() => perform(confirm)}>
        {actions[confirm]}
      </button>
    </div>}
    {error && <p className="warning" role="alert">{error}</p>}
    {notice && <p className="mask-notice" role="status">{notice}</p>}
    <div className="mask-footer">
      <button type="button" disabled={locked} onClick={() => { fill(defaultMasks); setDirty(true); setNotice('已清空编辑区，已保存的方案不变。') }}>清空</button>
      <button type="button" className="secondary" disabled={busy} onClick={close}>取消</button>
      <button type="button" className="primary" disabled={locked} onClick={() => perform('check')}>应用</button>
    </div>
  </dialog>
}
