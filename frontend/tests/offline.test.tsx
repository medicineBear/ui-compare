import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { Offline, Outcome, readyToRun, validDpi } from '../src/offline'

test('离线对比提供 PDF 对比方式、文件选择、DPI 输入和逐页提示', () => {
  const page = renderToStaticMarkup(<Offline initialMode="pdf"/>)
  for (const text of ['PDF 对比', '旧版 PDF', '新版 PDF', '选择旧版 PDF', '选择新版 PDF',
    '*.pdf', '逐页按页号对比，页数不等会标为待复核', '渲染 DPI', '差异阈值', '保存目录', '范围 20 到 600，默认 144']) {
    assert.ok(page.includes(text), text)
  }
  assert.match(page, /<input id="dpi"/)
  assert.match(page, /min="20"[^>]*max="600"[^>]*value="144"/)
  assert.match(page, /disabled=""[^>]*>开始对比/)
  assert.doesNotMatch(page, /旧版图片|新版图片|选择 PNG 图片/)
  assert.doesNotMatch(page, /<script|href=/)
})

test('PDF 模式要求双侧 PDF、输出目录、阈值和 DPI 合法', () => {
  for (const dpi of ['20', '144', '600']) assert.ok(validDpi(dpi), dpi)
  for (const dpi of ['', '19', '601', 'abc', '144.5']) assert.ok(!validDpi(dpi), dpi)
  const base = { before: 'a.pdf', after: 'b.pdf', output: 'out' }
  assert.ok(readyToRun('pdf', base, '12', '144'))
  assert.ok(!readyToRun('pdf', { ...base, before: '' }, '12', '144'))
  assert.ok(!readyToRun('pdf', { ...base, after: '' }, '12', '144'))
  assert.ok(!readyToRun('pdf', { ...base, output: '' }, '12', '144'))
  assert.ok(!readyToRun('pdf', base, '256', '144'))
  assert.ok(!readyToRun('pdf', base, '12', '19'))
  assert.ok(!readyToRun('pdf', base, '12', '601'))
  assert.ok(readyToRun('images', { before: 'a.png', after: 'b.png', output: 'out' }, '12', '19'))
  assert.ok(readyToRun('replay', { source: 'task', output: 'out' }, '12', '0'))
  assert.ok(readyToRun('demo', { output: 'out' }, '12', '0'))
  assert.ok(!readyToRun('demo', {}, '12', '144'))
})

test('PDF 结果复用 Outcome 显示逐页区域与像素统计并提示页数不等', () => {
  const page = renderToStaticMarkup(<Outcome pdf disabled={false} open={() => {}} result={{
    status: 'complete', comparisonStatus: 'complete', verdict: 'changed', report: 'out/report.html',
    regions: 2, comparable: 15200, changed: 900,
  }}/>)
  for (const text of ['发现差异', '2 个区域', '共同可比 15,200 像素', '变化 900 像素',
    '逐页按页号对比，页数不等会标为待复核', '打开报告']) {
    assert.ok(page.includes(text), text)
  }
  const partial = renderToStaticMarkup(<Outcome pdf disabled={false} open={() => {}} result={{
    status: 'partial', comparisonStatus: 'review', verdict: 'unknown', report: 'out/report.html',
    regions: 2, comparable: 15200, changed: 0,
  }}/>)
  for (const text of ['部分完成', '有单侧区域待复核', '结论待定']) assert.ok(partial.includes(text), text)
  assert.doesNotMatch(page, /<script|href=/)
})
