import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { DiagnosisPanel, TabList, type DialogDiagnosis, type EdgeState } from '../src/edge'

const pair = { before: 'a', after: 'b' }
const state: EdgeState = {
  connected: true, managed: true, total: 2, skipped: {}, bound: pair,
  tabs: [1, 2].map(number => ({ key: number === 1 ? 'a' : 'b', number, title: '同名页面', origin: 'https://orders.test' })),
}
const item = {
  tag: 'dialog', reason: 'dialog[open]', width: 680, height: 420, frames: 2, hasTitle: true,
}
const diagnosis: DialogDiagnosis = {
  at: 1000,
  before: { count: 6, items: [item, { ...item, tag: 'div', reason: 'role=dialog' },
    { ...item, tag: 'section', reason: 'role=alertdialog' },
    { ...item, tag: 'form', reason: 'aria-modal=true' },
    { ...item, tag: 'dialog', reason: 'dialog[open]', frames: 0, hasTitle: false }] },
  after: { count: 0, items: [] },
}

test('绑定后显示弹窗诊断入口，未绑定不显示', () => {
  const props = { pair, select: () => {}, run: () => {}, busy: false }
  assert.match(renderToStaticMarkup(<TabList state={state} {...props}/>), /弹窗诊断/)
  assert.doesNotMatch(renderToStaticMarkup(<TabList state={{ ...state, bound: undefined }} {...props}/>), /弹窗诊断/)
  const working = renderToStaticMarkup(<TabList state={state} {...props} busy cancelProbe={() => {}}/>)
  assert.doesNotMatch(working, /弹窗诊断/)
})

test('标签诊断显示累计识别、关闭、跳转与事件补回统计', () => {
  const props = { pair, select: () => {}, run: () => {}, busy: false }
  const withStats = { ...state, stats: { recovered: 1, opened: 5, closed: 2, navigated: 3 } }
  const html = renderToStaticMarkup(<TabList state={withStats} {...props}/>)
  for (const text of ['事件补回 1 个', '累计识别 5 个', '关闭 2 个', '主页面跳转 3 次']) {
    assert.ok(html.includes(text), text)
  }
  assert.doesNotMatch(html, /<script|href=/)
})

test('诊断只显示数量、依据、尺寸、框架数和标题存在布尔值', () => {
  const html = renderToStaticMarkup(<DiagnosisPanel diagnosis={diagnosis} busy={false} manual={() => {}} close={() => {}}/>)
  for (const text of ['弹窗诊断完成', '旧版 · 主文档', '新版 · 主文档', '识别到 6 个弹窗', '未识别到标准弹窗',
    'dialog[open]', 'role=dialog', 'role=alertdialog', 'aria-modal=true', '680 × 420',
    '直接包含框架 2 个', '有标题', '未提供标题', '仅列出前 5 个',
    '自动识别只检查主文档', '嵌套弹窗只计最内层', '切换到手动点选', '关闭']) {
    assert.ok(html.includes(text), text)
  }
  assert.doesNotMatch(html, /<img|<iframe|<script|href=|hasTitle|"label"/)
})

test('诊断面板拒绝未知元素名和原因，并区分自动冲突状态', () => {
  const unsafe: DialogDiagnosis = {
    at: 1001,
    before: { count: 1, items: [{ ...item, tag: 'x-private-order', reason: 'aria-label=机密标题', hasTitle: false }] },
    after: { count: 0, items: [] },
    mismatch: '只有旧版识别到弹窗，请在两侧打开对应画面',
  }
  const html = renderToStaticMarkup(<DiagnosisPanel diagnosis={unsafe} busy={false} manual={() => {}} close={() => {}}/>)
  for (const text of ['弹窗检查未通过', '只有旧版识别到弹窗，请在两侧打开对应画面', '其他元素', '标准弹窗', '未提供标题']) {
    assert.ok(html.includes(text), text)
  }
  assert.doesNotMatch(html, /x-private-order|机密标题|弹窗诊断完成|<img|<script/)
})
