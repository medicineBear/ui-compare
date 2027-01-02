import { strict as assert } from 'node:assert'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { App, Preview } from '../src/preview'
import { Offline, Outcome } from '../src/offline'
import { TabList, reconcile, type EdgeState } from '../src/edge'
import './masks.test'
import './pairing.test'
import './capture.test'
import './diagnosis.test'
import './scene.test'
import './offline.test'

const samples = ['auto', 'demo', 'scene'].map(name =>
  JSON.parse(readFileSync('../examples/' + name + '.json', 'utf8'))
)

test('默认显示订单表格，并列出全部三个场景', () => {
  const page = renderToStaticMarkup(<App list={samples}/>)
  for (const item of samples) assert.ok(page.includes(item.scenario))
  assert.match(page, /\.table-body/)
  assert.match(page, /role=grid/)
})

for (const data of samples) {
  test(data.scenario + ' 的规则与 JSON 视图', () => {
    const page = renderToStaticMarkup(<Preview data={data} json={false}/>)
    assert.ok(page.includes(data.before))
    assert.ok(page.includes(data.after))
    assert.doesNotMatch(page, /href=|<iframe|<script/)
    if (data.scenario === 'orders-auto') {
      assert.match(page, /自动识别/)
      assert.doesNotMatch(page, /框架路径/)
    } else if (data.scenario === 'edge-nested-frame') {
      assert.equal(page.match(/iframe\[title=inner\]/g)?.length, 2)
      assert.equal(page.match(/\.grid/g)?.length, 2)
    } else {
      assert.match(page, /iframe\[title=明细\]/)
      assert.match(page, /order-key/)
      assert.match(page, /600 秒/)
    }
    const raw = renderToStaticMarkup(<Preview data={data} json={true}/>)
    assert.match(raw, /<pre>/)
    assert.ok(raw.includes(data.scenario))
    assert.doesNotMatch(raw, /<section>/)
  })
}

test('离线对比保留场景入口，未选图片时不能直接开始', () => {
  assert.match(renderToStaticMarkup(<App list={samples}/>), /离线对比/)
  const page = renderToStaticMarkup(<Offline/>)
  assert.match(page, /图片对比/)
  assert.match(page, /模拟验证/)
  assert.match(page, /快照重放/)
  assert.match(page, /PDF 对比/)
  assert.match(page, /已脱敏/)
  assert.match(page, /disabled=""[^>]*>开始对比/)
})

test('部分结果与待复核证据不会显示成零变化通过', () => {
  const page = renderToStaticMarkup(<Outcome disabled={false} open={() => {}} result={{
    status: 'partial', comparisonStatus: 'review', verdict: 'unknown', report: 'out/<script>',
    regions: 1, comparable: 0, changed: 0,
  }}/>)
  assert.match(page, /结论待定/)
  assert.match(page, /待复核/)
  assert.match(page, /部分完成/)
  assert.match(page, /没有共同可比像素/)
  assert.doesNotMatch(page, /变化 0 像素|<script>/)
})

const samePages: EdgeState = {
  connected: true, managed: true, total: 3, skipped: { 空白页: 1 },
  tabs: ['a', 'b'].map((key, n) => ({ key, number: n + 1, title: '同名订单', origin: 'https://orders.test' })),
}

test('同名同址标签按编号展示，绑定前可置前并区分方向', () => {
  assert.match(renderToStaticMarkup(<App list={samples}/>), /Edge 标签页/)
  const page = renderToStaticMarkup(<TabList state={samePages} pair={{ before: 'a', after: '' }}
    select={() => {}} busy={false} run={() => {}}/>)
  assert.equal(page.match(/同名订单/g)?.length, 2)
  assert.match(page, /置前标签 1/)
  assert.match(page, /置前标签 2/)
  assert.match(page, /将标签 1 选为新版" disabled=""/)
  assert.match(page, /disabled=""[^>]*>绑定标签页/)
  assert.match(page, /空白页/)
  assert.doesNotMatch(page, /<iframe|href=|<script/)
})

test('绑定后锁定方向，刷新重排保留选择，身份失效不按同址替换', () => {
  const pair = { before: 'b', after: 'a' }
  const bound = { ...samePages, bound: pair }
  const page = renderToStaticMarkup(<TabList state={bound} pair={pair} select={() => {}} busy={false} run={() => {}}/>)
  assert.match(page, /旧版 #2/)
  assert.match(page, /新版 #1/)
  assert.match(page, /解除绑定/)
  assert.deepEqual(reconcile(pair, { ...samePages, tabs: [...samePages.tabs].reverse() }, false), pair)
  assert.deepEqual(reconcile(pair, { ...samePages, tabs: [samePages.tabs[0]] }, false), { before: '', after: 'a' })
  assert.deepEqual(reconcile(pair, samePages, true), { before: '', after: '' })
  assert.deepEqual(reconcile({ before: '', after: '' }, bound, false), pair)
})

test('仅绑定后显示探测入口，探测过程可以取消', () => {
  const pair = { before: 'a', after: 'b' }
  const props = { pair, select: () => {}, run: () => {}, busy: false }
  assert.doesNotMatch(renderToStaticMarkup(<TabList state={samePages} {...props}/>), /探测页面/)
  const state = { ...samePages, bound: pair }
  assert.match(renderToStaticMarkup(<TabList state={state} {...props}/>), /探测页面/)
  const working = renderToStaticMarkup(<TabList state={state} {...props} busy cancelProbe={() => {}}/>)
  assert.match(working, /取消探测/)
  assert.doesNotMatch(working, /探测页面/)
})

test('探测结果区分来源确认、隐藏、空白、加载、密码框与显示环境差异', () => {
  const pair = { before: 'a', after: 'b' }
  const display = { width: 1024, height: 720, dpr: 2, scale: 1, language: 'zh-CN', dark: false }
  const state: EdgeState = {
    ...samePages, bound: pair,
    probe: { at: 10000, token: 'opaque-proof',
      before: { display, frames: [
        { depth: 0, status: 'ok', password: true, regions: [
          { kind: 'element', axes: 'xy', visible: true, virtual: false, viewport: [200, 80], extent: [400, 250], insets: [40, 20, 0, 0] },
        ] },
        { depth: 1, status: 'approval', source: 'https://extra.test' },
        { depth: 1, status: 'hidden' }, { depth: 1, status: 'empty' },
      ] },
      after: { display: { ...display, width: 1200 }, frames: [
        { depth: 0, status: 'ok' }, { depth: 1, status: 'loading' }, { depth: 1, status: 'blocked' },
      ] },
    },
  }
  const page = renderToStaticMarkup(<TabList state={state} pair={pair} select={() => {}} busy={false} run={() => {}}/>)
  for (const label of ['旧版 · 框架 1', 'https://extra.test', '已隐藏', '确认空白', '加载中', '已阻止', '可见密码框', '视口大小不一致', '双向', '左 40 px', '上 20 px']) {
    assert.ok(page.includes(label), label)
  }
  assert.match(page, /disabled=""[^>]*>确认来源并继续探测/)
  assert.doesNotMatch(page, /opaque-proof|<iframe|<script|href=/)
})
