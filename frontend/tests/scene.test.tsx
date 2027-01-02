import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { App } from '../src/preview'
import { captureAccess, captureImportInput, CaptureWorkspace, type CaptureState } from '../src/capture'
import type { EdgeState } from '../src/edge'
import { defaultMasks } from '../src/masks'
import { ImportedScene, importFailure, type ImportSummary, type SceneImport } from '../src/scene'

const summary: ImportSummary = {
  revision: 3, scenario: '订单导入', before: 'https://old.test', after: 'https://new.test',
  scope: 'dialog', discover: false, regions: 2, pending: 1, masks: 1, valueMasks: 2,
  dates: true, allow: 1, issues: 0, state: true, dialog: true, ignoreTime: 'seconds',
  defaultMasks: true, maxTiles: 100, timeout: 60,
}
const imported: SceneImport = {
  scene: summary, busy: false, error: '',
  pick: async () => {}, clear: async () => {}, sync: () => {},
}
const pair = { before: 'left-key', after: 'right-key' }
const view = { frames: [{ depth: 0, status: 'ok' as const }] }
const edge: EdgeState = {
  connected: true, managed: true, bound: pair, tabs: [], total: 2, skipped: {},
  probe: { before: view, after: view, at: 500, review: 'opaque-review' },
}
const task: CaptureState = { scope: 'auto', threshold: 12, running: false, progress: { stage: '', percent: 0 }, import: summary }
const render = (current: CaptureState, state?: EdgeState) => renderToStaticMarkup(
  <CaptureWorkspace task={current} access={captureAccess(state)} busy={false} change={() => {}} sceneImport={imported}/>,
)

test('配置文件区提供导入入口，脱敏摘要不展示私密选择器或遮挡原文', () => {
  const page = renderToStaticMarkup(<App/>)
  for (const text of ['配置文件', '导入配置文件', '参数说明', '字段与作用']) {
    assert.ok(page.includes(text), text)
  }
  assert.doesNotMatch(page, /PRIVATE|<script|href=/)
  const html = renderToStaticMarkup(<ImportedScene {...imported}/>)
  for (const text of ['订单导入', 'https://old.test', 'https://new.test', '仅当前弹窗', '2 个',
    '待确认 1 项', '强制遮挡 1 条', '自定义 2 条', '忽略日期', '只忽略秒数', '默认遮挡开启',
    '含状态标记', '含弹窗选择器', '允许来源 1 个', '每区 100 块', '时限 60 秒', '清除配置', '脱敏摘要']) {
    assert.ok(html.includes(text), text)
  }
  assert.doesNotMatch(html, /PRIVATE|\.old-private|\.new-private|#private|<script|href=/)
  assert.match(html, /参数说明：配置文件字段与作用/)
  assert.match(html, /不暴露私密选择器|不暴露私密选择器、入口路径/)
  assert.match(html, /遮挡原文/)
  const hiddenParams = renderToStaticMarkup(<ImportedScene {...imported} showPick={false} showParams={false}/>)
  assert.doesNotMatch(hiddenParams, /参数说明：配置文件字段与作用/)
})

test('导入校验错误清晰展示，保留重试入口', () => {
  assert.equal(importFailure(400, ' 配置文件 JSON 无效，请检查字段名、重复项、空值和数据类型 '),
    '配置文件 JSON 无效，请检查字段名、重复项、空值和数据类型')
  assert.equal(importFailure(409, '导入的配置文件已变更或已取消，请重新导入'), '导入的配置文件已变更或已取消，请重新导入')
  assert.equal(importFailure(413, ''), '配置文件超过 4 MiB 上限。')
  assert.equal(importFailure(500, 'internal private stack'), '无法读取配置文件，请检查文件、权限和大小后重试。')
  const html = renderToStaticMarkup(<ImportedScene {...imported} scene={undefined}
    error="配置文件 JSON 无效，请检查字段名、重复项、空值和数据类型"/>)
  assert.match(html, /role="alert"/)
  assert.match(html, /配置文件 JSON 无效/)
  assert.match(html, /导入配置文件/)
  assert.doesNotMatch(html, /PRIVATE|\.old-private|\.new-private|#private|私密配置|<script|href=/)
})

test('导入采集请求只传导入版本、阈值和已核对访问，不覆盖配置范围与遮挡', () => {
  const access = { before: 'left', after: 'right', review: 'opaque-review' }
  const draft = { scope: 'page' as const, threshold: '12', masks: defaultMasks, confirmed: true }
  assert.deepEqual(captureImportInput(access, 4, draft), {
    ...access, confirmed: true, threshold: 12, importRevision: 4,
  })
  assert.equal(captureImportInput(undefined, 4, draft), undefined)
  assert.equal(captureImportInput(access, 4, { ...draft, confirmed: false }), undefined)
  assert.equal(captureImportInput(access, 0, draft), undefined)
  for (const threshold of ['', '-1', '3.5', '256', '1e2']) {
    assert.equal(captureImportInput(access, 4, { ...draft, threshold }), undefined)
  }
})

test('已导入配置复用已核对绑定并显示脱敏摘要，未绑定时给出清晰提示', () => {
  const html = render(task, edge)
  for (const text of ['订单导入', '仅当前弹窗', '默认遮挡开启', '按导入配置执行', '差异阈值',
    '导入配置将按其中的默认遮挡开关', '开始采集', '清除配置']) {
    assert.ok(html.includes(text), text)
  }
  assert.doesNotMatch(html, /自定义遮挡|默认遮挡敏感控件|opaque-review|left-key|right-key|<script|<iframe/)
  const unbound = render(task, { ...edge, bound: undefined })
  assert.match(unbound, /请先完成连接、绑定、页面探测和来源授权/)
  assert.match(unbound, /导入配|订单导入/)
  assert.doesNotMatch(unbound, /开始采集|opaque-review/)
})
