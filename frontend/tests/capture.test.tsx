import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { captureAccess, captureInput, CaptureWorkspace, type CaptureState } from '../src/capture'
import type { EdgeState } from '../src/edge'
import { ProbeResult, type Probe } from '../src/probe'
import { defaultMasks } from '../src/masks'

const pair = { before: 'left-key', after: 'right-key' }
const view = { frames: [{ depth: 0, status: 'ok' as const }] }
const probe: Probe = { before: view, after: view, at: 500, review: 'opaque-review' }
const state: EdgeState = { connected: true, managed: true, bound: pair, tabs: [], total: 2, skipped: {}, probe }
const task: CaptureState = { scope: 'auto', threshold: 12, running: false, progress: { stage: '', percent: 0 } }
const side = { revision: 1, size: [800, 400], visibleSize: [800, 400], bounds: [20, 30, 800, 400], frames: 3, regions: 2 } as const
const manual: CaptureState = { ...task, scope: 'manual', output: 'destination', preview: {
  revision: 7, at: 1000, review: probe.review!, warnings: ['新版选区仅部分可见'],
  before: { ...side }, after: { ...side, revision: 2, visibleSize: [400, 400] },
} }
const render = (current: CaptureState, edge: EdgeState = state) => renderToStaticMarkup(
  <CaptureWorkspace task={current} access={captureAccess(edge)} busy={false} change={() => {}}/>,
)

test('探测通过后才能采集，待确认和阻止状态不放行，界面隐藏授权令牌', () => {
  assert.equal(captureAccess(undefined), undefined)
  for (const edge of [
    { ...state, connected: false }, { ...state, bound: undefined }, { ...state, probe: undefined },
    { ...state, probe: { ...probe, token: 'pending' } }, { ...state, probe: { ...probe, blocked: '有密码框' } },
  ]) assert.doesNotMatch(render(task, edge), /开始采集|自定义遮挡/)
  const blocked = renderToStaticMarkup(<ProbeResult report={{ ...probe, blocked: '页面缩放不同' }} busy={false} approve={() => {}}/>)
  assert.match(blocked, /页面缩放不同/)
  assert.doesNotMatch(blocked, /opaque-review/)
  const html = render(task)
  for (const text of ['自动识别', '整页', '弹窗', '手动点选', '自定义遮挡', '默认遮挡敏感控件/隐私元素', '默认不自动遮挡', '差异阈值', '保存目录']) assert.ok(html.includes(text), text)
  assert.doesNotMatch(html, /type="checkbox" checked=""\/> 默认遮挡敏感控件\/隐私元素/)
  assert.match(html, /disabled=""[^>]*>开始采集/)
  assert.doesNotMatch(html, /opaque-review|left-key|right-key|<script|<iframe/)
  assert.match(render({ ...task, scope: 'manual' }), /点选旧版和新版/)
})

test('请求限定为已核对的绑定、范围、整数阈值和本次遮挡，不携带路径', () => {
  const access = captureAccess(state)
  const draft = { scope: 'auto' as const, threshold: '12', masks: defaultMasks, confirmed: true }
  assert.equal(captureInput(undefined, draft), undefined)
  assert.equal(captureInput(access, { ...draft, confirmed: false }), undefined)
  for (const threshold of ['', '-1', '3.5', '256', '1e2']) {
    assert.equal(captureInput(access, { ...draft, threshold }), undefined)
  }
  for (const threshold of ['0', '255']) {
    assert.deepEqual(captureInput(access, { ...draft, scope: 'manual', threshold }), {
      ...pair, review: probe.review, confirmed: true, scope: 'manual', threshold: +threshold, ...defaultMasks,
    })
  }
  assert.deepEqual(captureInput(access, { ...draft, masks: { ...defaultMasks, defaultMasks: true } }), {
    ...pair, review: probe.review, confirmed: true, scope: 'auto', threshold: 12,
    ignoreTime: 'off', defaultMasks: true, valueMasks: { dates: false, rules: [] },
  })
})

test('连接前可设置输出，预览期间锁定已确认的目录', () => {
  const html = render({ ...task, output: 'saved', outputWarning: '仅当前窗口' }, { connected: false } as EdgeState)
  for (const text of ['saved', '恢复默认', '报告目录', '目录名称', '留空自动命名', '仅当前窗口']) assert.ok(html.includes(text))
  assert.match(html, /type="checkbox" checked=""\/>自动打开报告/)
  assert.doesNotMatch(html, /开始采集/)
  const preview = render({ ...manual, destination: 'saved/测试 01' })
  assert.match(preview, /saved\/测试 01/)
  assert.doesNotMatch(preview, /目录名称|恢复默认|自动打开报告/)
})

test('手动预览按两侧相同比例显示，加载完成前不能确认，允许单侧重选', () => {
  const html = render(manual)
  for (const text of ['重选旧版', '重选新版', '新版选区仅部分可见', '放弃预览',
    '/api/capture/preview/before?revision=7', '/api/capture/preview/after?revision=7',
    '旧版 #1', '新版 #2', '400 × 400']) assert.ok(html.includes(text), text)
  assert.match(html, /disabled=""[^>]*>仍然继续采集/)
  assert.doesNotMatch(html, /opaque-review|开始采集|自定义遮挡/)
  assert.match(html, /min\(100%, 400px\)/)
  assert.match(html, /min\(50%, 200px\)/)
})

test('导航使预览过期，保留放弃操作并阻止重选和确认', () => {
  const html = render(manual, { ...state, probe: { ...probe, review: 'other' } })
  assert.match(html, /重新探测/)
  assert.match(html, /放弃预览/)
  assert.doesNotMatch(html, /仍然继续采集|重选旧版|<img|other|opaque-review/)
})

test('诊断冲突时隐藏重复错误，外部切换到手动点选可直接展示提示', () => {
  const mismatch = '只有旧版识别到弹窗，请在两侧打开对应画面'
  const diagnosis = {
    at: 1000, mismatch,
    before: { count: 1, items: [{ tag: 'div', reason: 'role=dialog', width: 680, height: 420, frames: 0, hasTitle: false }] },
    after: { count: 0, items: [] },
  }
  const props = { task: { ...task, error: mismatch }, access: captureAccess(state), busy: false, change: () => {} }
  const hidden = renderToStaticMarkup(<CaptureWorkspace {...props} scope="manual" diagnosis={diagnosis}/>)
  assert.match(hidden, /点选旧版和新版/)
  assert.doesNotMatch(hidden, /只有旧版识别到弹窗/)
  const visible = renderToStaticMarkup(<CaptureWorkspace {...props}/>)
  assert.match(visible, /只有旧版识别到弹窗/)
})

test('重新打开工作区时无需等待 Edge，就能取消采集或查看报告', () => {
  const disconnected = { ...state, connected: false, probe: undefined, bound: undefined }
  const running = render({ ...manual, running: true, progress: { stage: '正在采集新版', percent: 26 } }, disconnected)
  assert.match(running, /正在采集新版/)
  assert.match(running, /取消任务/)
  assert.doesNotMatch(running, /放弃预览|<img|重新探测/)
  const done = render({ ...task, result: { status: 'partial', comparisonStatus: 'review', verdict: 'unknown',
    report: 'output/report.html', regions: 2, comparable: 0, changed: 0 } }, disconnected)
  assert.match(done, /打开报告/)
  assert.match(done, /部分完成/)
  assert.match(done, /待复核/)
  assert.match(done, /手动配对/)
  assert.match(done, /没有共同可比像素/)
  assert.doesNotMatch(done, /未发现差异/)
})
