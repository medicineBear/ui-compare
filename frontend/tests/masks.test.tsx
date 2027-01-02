import assert from 'node:assert/strict'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { MaskEditor, MaskSettings, defaultMasks, type MaskOptions } from '../src/masks'

const value: MaskOptions = { ignoreTime: 'seconds', defaultMasks: true, valueMasks: { dates: true, rules: ['synthetic-{数字}', '<tag>'] } }

test('主界面只显示遮挡数量，默认关闭时间过滤，任务期间锁定选项', () => {
  const empty = renderToStaticMarkup(<MaskSettings value={defaultMasks} onChange={() => {}}/>)
  assert.match(empty, /value="off" selected=""/)
  assert.doesNotMatch(empty, /<dialog|自定义遮挡（/)
  const active = renderToStaticMarkup(<MaskSettings value={value} onChange={() => {}} disabled/>)
  assert.match(active, /自定义遮挡（3）/)
  assert.match(active, /value="seconds" selected=""/)
  assert.doesNotMatch(active, /synthetic|&lt;tag|<tag>/)
  assert.match(active, /disabled=""[^>]*>自定义遮挡/)
})

test('自定义遮挡编辑区区分应用和保存，提供时间示例、方案管理及明文提醒', () => {
  const page = renderToStaticMarkup(<MaskEditor value={value} close={() => {}} onChange={() => {}}/>)
  for (const label of ['<dialog', '只忽略秒数', '忽略时分秒', '忽略全部日期', '默认遮挡敏感控件/隐私元素', '默认不自动遮挡', '加载', '另存为', '覆盖保存', '重命名', '删除', '明文', '应用', '清空', '取消']) {
    assert.ok(page.includes(label), label)
  }
  assert.match(page, /class="covered">03</)
  assert.match(page, /synthetic-\{数字\}/)
  assert.match(page, /&lt;tag&gt;/)
  assert.doesNotMatch(page, /<tag>/)
  assert.match(page, /autoComplete="off"/)
})

test('遮挡规则编辑区支持 class 和标签规则并给出边界提示', () => {
  const rules = ['class:order-row', 'tag:iframe', '流水号{编号}']
  const page = renderToStaticMarkup(
    <MaskEditor value={{ ignoreTime: 'off', defaultMasks: false, valueMasks: { dates: false, rules } }} close={() => {}} onChange={() => {}}/>
  )
  for (const text of ['遮挡规则', 'class:order-row', 'tag:iframe', '开放 Shadow DOM', '伪类', '命中编号']) {
    assert.ok(page.includes(text), text)
  }
  assert.match(page, /class:order-row\ntag:iframe/)
  assert.match(page, /流水号\{编号\}/)
  assert.doesNotMatch(page, /<tag>/)
})

test('默认遮挡开关默认关闭，可开启并在编辑区显示', () => {
  const off = renderToStaticMarkup(<MaskSettings value={defaultMasks} onChange={() => {}}/>)
  assert.match(off, /默认遮挡敏感控件\/隐私元素/)
  assert.doesNotMatch(off, /type="checkbox" checked=""/)
  const enabled = { ...defaultMasks, defaultMasks: true }
  const on = renderToStaticMarkup(<MaskSettings value={enabled} onChange={() => {}}/>)
  assert.match(on, /type="checkbox" checked=""\/> 默认遮挡敏感控件\/隐私元素/)
  const editor = renderToStaticMarkup(<MaskEditor value={enabled} close={() => {}} onChange={() => {}}/>)
  assert.match(editor, /默认不自动遮挡/)
  assert.match(editor, /type="checkbox" checked=""\/> 默认遮挡敏感控件\/隐私元素/)
})
