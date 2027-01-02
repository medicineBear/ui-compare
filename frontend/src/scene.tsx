import { useCallback, useEffect, useState } from 'react'

export type ImportSummary = {
  revision: number
  scenario: string
  before: string
  after: string
  scope: 'auto' | 'page' | 'dialog'
  discover: boolean
  regions: number
  pending: number
  masks: number
  valueMasks: number
  dates: boolean
  allow: number
  issues: number
  state: boolean
  dialog: boolean
  ignoreTime: string
  defaultMasks: boolean
  maxTiles: number
  timeout: number
}

export type SceneImport = {
  scene?: ImportSummary
  busy: boolean
  error: string
  pick: () => Promise<void>
  clear: () => Promise<void>
  sync: (next?: ImportSummary) => void
}

export type ConfigParameter = {
  name: string
  required: boolean
  description: string
  example: string
}

export const configParameters: ConfigParameter[] = [
  {
    name: 'scenario',
    required: true,
    description: '脱敏场景名，会写入报告；不能为空、不能包含 :// 或控制字符。',
    example: '"scenario": "示例配置"',
  },
  {
    name: 'before',
    required: true,
    description: '旧版入口地址；必须是主机名有效、不含账号或密码的 HTTP(S) URL。',
    example: '"before": "https://old.example.test/list"',
  },
  {
    name: 'after',
    required: true,
    description: '新版入口地址；校验规则与 before 相同，登录复核时须与旧版入口匹配。',
    example: '"after": "https://new.example.test/list"',
  },
  {
    name: 'scope',
    required: false,
    description: '采集范围：auto 有对应弹窗时优先弹窗、否则整页；page 整页；dialog 仅当前弹窗。默认 auto。',
    example: '"scope": "dialog"',
  },
  {
    name: 'allow',
    required: false,
    description: '额外允许访问的来源数组，按协议、主机和端口授权整个来源；省略或空数组表示仅入口来源。',
    example: '"allow": ["https://forms.example.test"]',
  },
  {
    name: 'state',
    required: false,
    description: '业务状态标记锚点，用于核对两侧处于同一业务状态；可用 before/after 分别指定，两侧都必须有有效 CSS 选择器，且不会自动遮挡状态文字。',
    example: '"state": {"selector": "[data-test=status]" }',
  },
  {
    name: 'masks',
    required: false,
    description: '强制遮挡锚点列表，每条规则两侧都必须能唯一定位；失效、重复或缺失会阻止截图写盘，可用 before/after 分别定位。',
    example: '"masks": [{"selector": ".mask-target"}]',
  },
  {
    name: 'valueMasks',
    required: false,
    description: '自定义遮挡规则：rules 支持普通文字、编号（前缀{数字} 或 前缀{编号}）、表格列（{列}表头）、class:名称、tag:标签、日期（前缀{日期}），也可通过 dates 忽略全部日期；时间忽略见 ignoreTime。不接受正则、伪类或脚本。',
    example: '"valueMasks": {"dates": true, "rules": ["单号{编号}", "{列}金额", "class:order-row", "tag:iframe"]}',
  },
  {
    name: 'dates',
    required: false,
    description: '位于 valueMasks 内，是否忽略全部日期（四位年开头的年、月、日，支持短横线、斜杠、点和中文年月日）；默认 false。',
    example: '"valueMasks": {"dates": true}',
  },
  {
    name: 'regions',
    required: false,
    description: '采集区域列表：省略时自动发现，显式 [] 且无待确认项时只采初始视口；每项含唯一脱敏 key、selector 滚动容器、frames 从外到内的 iframe 选择器、insets 按左/上/右/下四个非负 CSS 像素，可设 virtual；before/after 对象可覆盖共享字段（包括 false、空数组和全零边界）。',
    example: '"regions": [{"key": "列表区域", "frames": ["iframe[title=子框架]"], "selector": ".grid", "insets": [40, 100, 0, 0], "before": {"selector": ".before-grid"}, "after": {"frames": ["iframe[title=内层框]"], "selector": "[role=grid]"}}]',
  },
  {
    name: 'dialogSelector',
    required: false,
    description: '弹窗选择器：可写一个共用 CSS 选择器，或用 before/after 分别指定；dialog 范围与手动选区要求配合使用。',
    example: '"dialogSelector": {"before": ".dialog-old", "after": ".dialog-new"}',
  },
  {
    name: 'requiresDialogSelector',
    required: false,
    description: '自动发现导出标记：为 true 时必须同时设置 scope 为 dialog 并提供两侧 dialogSelector，保留手动选区定位要求。',
    example: '"requiresDialogSelector": true',
  },
  {
    name: 'requiresValueMasks',
    required: false,
    description: '自动发现导出标记：为 true 时必须补填非空 valueMasks.rules，避免省略遮挡原文后误用。',
    example: '"requiresValueMasks": true',
  },
  {
    name: 'pending',
    required: false,
    description: '待确认单侧项列表（side、id、category、target 等），保留另一侧缺失、歧义或跳过证据；保留 pending 或发现异常时不能省略 regions，无已配对区域可填 []，可用 bindings 一对一配对。',
    example: '"pending": [{"side": "before", "id": "R001", "category": "removed", "target": {"selector": ".grid"}}]',
  },
  {
    name: 'bindings',
    required: false,
    description: '把旧版、新版待确认候选按编号一对一绑定为区域；只能引用尚未配对的不同候选，重复使用、缺失编号或区域名冲突都会阻止读取。',
    example: '"bindings": {"R002": "R005"}',
  },
  {
    name: 'discoveryIssues',
    required: false,
    description: '发现时的框架异常列表；界面和报告只保留数量提示，不写入任意异常文字。非空时必须同时保留 regions。',
    example: '"discoveryIssues": ["框架读取异常"]',
  },
  {
    name: 'maxTiles',
    required: false,
    description: '每轮每区最多分块数，正整数，默认 100、上限 100，超过上限按 100 截断。',
    example: '"maxTiles": 100',
  },
  {
    name: 'timeout',
    required: false,
    description: '单任务时限（秒），正整数，默认 600、上限 600，超过上限按 600 截断。',
    example: '"timeout": 600',
  },
  {
    name: 'defaultMasks',
    required: false,
    description: '是否默认遮挡输入控件（input、textarea、select、contenteditable）和带 data-private 的元素，默认 false；可见密码框或验证码输入框始终阻止采集。',
    example: '"defaultMasks": true',
  },
  {
    name: 'ignoreTime',
    required: false,
    description: '时间忽略模式：off 正常对比（默认）、seconds 只忽略秒数、time 忽略时分秒；只处理同一文本节点中的有效时间，可能影响历史业务时间。',
    example: '"ignoreTime": "seconds"',
  },
]

const scopeNames: Record<string, string> = { auto: '自动识别', page: '整页', dialog: '仅当前弹窗' }
const timeNames: Record<string, string> = { off: '正常对比', seconds: '只忽略秒数', time: '忽略时分秒' }
const fallbackError = '无法读取配置文件，请检查文件、权限和大小后重试。'

export function importFailure(status: number, text: string): string {
  const clean = text.trim()
  if ((status === 400 || status === 409) && clean) return clean
  if (status === 413) return '配置文件超过 4 MiB 上限。'
  return fallbackError
}

export function useImportedScene(): SceneImport {
  const [scene, setScene] = useState<ImportSummary>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const sync = useCallback((next?: ImportSummary) => setScene(next), [])

  useEffect(() => {
    let active = true
    fetch('/api/capture').then(async response => {
      if (!response.ok) throw new Error()
      const state: { import?: ImportSummary } = await response.json()
      if (active) setScene(state.import)
    }).catch(() => {})
    return () => { active = false }
  }, [])

  async function pick() {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      const response = await fetch('/api/capture/import', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}',
      })
      if (!response.ok) throw new Error(importFailure(response.status, await response.text()))
      const state: { import?: ImportSummary } = await response.json()
      setScene(state.import)
    } catch (reason) {
      setError(reason instanceof Error && reason.message ? reason.message : fallbackError)
    } finally {
      setBusy(false)
    }
  }

  async function clear() {
    const previous = scene
    setError('')
    if (!previous) return
    setBusy(true)
    setScene(undefined)
    try {
      const response = await fetch('/api/capture/clearimport', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}',
      })
      if (!response.ok) throw new Error(importFailure(response.status, await response.text()))
    } catch (reason) {
      // Keep the displayed summary consistent when the server rejected the
      // clear request; a later capture still replaces the staged config.
      setScene(previous)
      setError(reason instanceof Error && reason.message ? reason.message : fallbackError)
    } finally {
      setBusy(false)
    }
  }

  return { scene, busy, error, pick, clear, sync }
}

export function ConfigParameters() {
  const required = configParameters.filter(item => item.required).length
  return <section className="param-guide" aria-label="参数说明">
    <div className="section-title">
      <h2>参数说明：配置文件字段与作用</h2>
      <span>必填 {required} 项 · 可选 {configParameters.length - required} 项</span>
    </div>
    <p className="hint">配置文件使用 UTF-8 JSON，最多 4 MiB，单个数组最多 10,000 项。未知字段、重复字段、null、类型不符和无效遮挡规则都会阻止读取；下面每项给出字段作用和一个示例值。</p>
    <dl className="param-list">
      {configParameters.map(item => <div key={item.name}>
        <dt>
          <code>{item.name}</code>
          <span className={item.required ? 'required' : 'optional'}>{item.required ? '必填' : '可选'}</span>
        </dt>
        <dd>
          <p>{item.description}</p>
          <code className="param-example">{item.example}</code>
        </dd>
      </div>)}
    </dl>
    <p className="hint" role="note">脱敏边界：导入后界面与报告只展示场景名、协议/主机/端口、数量和布尔摘要，不暴露私密选择器、入口路径、查询参数、片段、允许来源列表或遮挡原文；原始配置文件不写入快照、HTTP 响应或日志。</p>
  </section>
}

export function ImportedScene({ scene, busy, error, pick, clear, showPick = true, showParams = true }: SceneImport & { showPick?: boolean, showParams?: boolean }) {
  return <>
    <section className="scene-import" aria-label="配置文件导入">
      {showPick && <button type="button" className="secondary import-pick" disabled={busy} onClick={() => { void pick() }}>
        {busy ? '正在读取配置文件…' : '导入配置文件'}
      </button>}
      {error && <p role="alert" className="warning">{error}</p>}
      {scene && <div className="import-summary" role="status">
        <div className="actions">
          <strong>{scene.scenario}</strong>
          <button type="button" className="secondary" disabled={busy} title="取消导入" onClick={() => { void clear() }}>清除配置</button>
        </div>
        <dl>
          <div><dt>旧版来源</dt><dd><code>{scene.before}</code></dd></div>
          <div><dt>新版来源</dt><dd><code>{scene.after}</code></dd></div>
          <div><dt>采集范围</dt><dd>{scopeNames[scene.scope] ?? '自动识别'}</dd></div>
          <div><dt>区域</dt><dd>{scene.discover ? '自动发现' : scene.regions + ' 个'}
            {scene.pending ? ' · 待确认 ' + scene.pending + ' 项' : ''}</dd></div>
          <div><dt>规则</dt><dd>强制遮挡 {scene.masks} 条 · 自定义 {scene.valueMasks} 条{scene.dates ? ' · 忽略日期' : ''}</dd></div>
          <div><dt>遮挡设置</dt><dd>{timeNames[scene.ignoreTime] ?? '正常对比'} · 默认遮挡{scene.defaultMasks ? '开启' : '关闭'}</dd></div>
          <div><dt>页面约束</dt><dd>{scene.state ? '含状态标记' : '无状态标记'} · {scene.dialog ? '含弹窗选择器' : '无弹窗选择器'} · 允许来源 {scene.allow} 个</dd></div>
          <div><dt>采集限制</dt><dd>每区 {scene.maxTiles} 块 · 时限 {scene.timeout} 秒{scene.issues ? ' · 发现异常 ' + scene.issues + ' 项' : ''}</dd></div>
        </dl>
        <p className="hint">仅展示脱敏摘要。在已绑定并授权的 Edge 上确认采集时应用，不导航页面。</p>
      </div>}
      {!scene && <p className="hint">尚未导入配置文件。点击「导入配置文件」选择手写配置或 scene.auto.local.json，界面只展示脱敏摘要。</p>}
    </section>
    {showParams && <ConfigParameters/>}
  </>
}
