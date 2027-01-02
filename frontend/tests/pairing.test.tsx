import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { PairWorkspace, firstFree, previewWidth, type PairingState } from '../src/pairing'

const catalog: NonNullable<PairingState['catalog']> = {
  threshold: 20,
  items: {
    before: [
      { id: 'R006', category: 'ambiguous', size: [800, 300] },
      { id: 'R007', category: 'removed', size: [400, 500] },
    ],
    after: [
      { id: 'R001', category: 'added', size: [200, 500] },
      { id: 'R002', category: 'ambiguous', size: [400, 150] },
    ],
  },
}
const task: PairingState = {
  paths: { source: 'original', output: 'destination' }, catalog, revision: 1,
  pairs: { R006: 'R002' }, dirty: false, running: false, progress: { stage: '', percent: 0 },
}
const page = (state: PairingState) => renderToStaticMarkup(
  <PairWorkspace task={state} busy={false} change={async () => undefined}/>,
)

test('手动配对保留原阈值，选中尚未使用的两侧区域', () => {
  const html = page(task)
  assert.match(html, /原报告阈值 20/)
  for (const text of ['destination', '目录名称', '恢复默认', '报告目录', '自动打开报告']) assert.ok(html.includes(text))
  assert.match(html, /疑似新增/)
  assert.match(html, /疑似删除/)
  assert.match(html, /配对歧义/)
  assert.match(html, /解除旧版 R006 与新版 R002 配对/)
  assert.match(html, /disabled=""[^>]*>重新对比/)
  assert.match(html, /disabled=""[^>]*>添加配对/)
  assert.deepEqual(firstFree(catalog.items, task.pairs), { before: 1, after: 0 })
  assert.deepEqual(firstFree(catalog.items, { R006: 'R002', R007: 'R001' }), { before: 0, after: 1 })
})

test('预览按相同比例缩放，单侧没有截图时不能添加', () => {
  const a = catalog.items.before[0], b = catalog.items.after[1]
  assert.equal(previewWidth(a, b), 'min(800px, 100%, 533.3333333333334px)')
  assert.equal(previewWidth(b, a), 'min(400px, 50%, 266.6666666666667px)')
  const html = page({ ...task, pairs: {}, catalog: { ...catalog, items: { before: [a], after: [] } } })
  assert.match(html, /没有可配对的单侧截图/)
  assert.match(html, /disabled=""[^>]*>添加配对/)
})

test('解除全部配对后允许重算，任务进行中能取消，保留待复核提示', () => {
  const cleared = { ...task, pairs: {}, dirty: true }
  assert.doesNotMatch(page(cleared), /disabled=""[^>]*>重新对比/)
  assert.match(page({ ...cleared, paths: { source: 'old' } }), /disabled=""[^>]*>重新对比/)
  const running = page({ ...cleared, running: true, progress: { stage: '准备证据', percent: 25 } })
  assert.match(running, /取消重算/)
  assert.match(running, /id="run-name"[^>]*disabled=""/)
  assert.match(running, /准备证据/)
  const report = page({ ...cleared, result: { status: 'partial', comparisonStatus: 'review', verdict: 'unknown',
    report: 'output/report.html', regions: 4, comparable: 0, changed: 0 } })
  assert.match(report, /待复核/)
  assert.match(report, /部分完成/)
  assert.match(report, /没有共同可比像素/)
  assert.doesNotMatch(report, /未发现差异/)
})

test('无原任务时展示自动带入失效提示，并保留手动选择入口', () => {
  const empty = page({ ...task, catalog: undefined, autoFillWarning: '当前报告任务已失效或目录被替换，请重新选择原任务目录。' })
  assert.match(empty, /当前报告任务已失效或目录被替换，请重新选择原任务目录/)
  assert.match(empty, /选择原任务目录/)
})
