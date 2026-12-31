import { strict as assert } from 'node:assert'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { App, Preview } from '../src/preview'
import { Offline, Outcome } from '../src/offline'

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
