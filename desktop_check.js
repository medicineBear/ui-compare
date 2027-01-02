// Executed only in the self-test window. Exercise the same React controls
// as an operator, including the refresh request and the final binding.
(async () => {
  const waitFor = async find => {
    for (let i = 0; i < 300; i++) {
      const found = find()
      if (found) return found
      await new Promise(resolve => setTimeout(resolve, 30))
    }
    throw Error()
  }
  const button = text => [...document.querySelectorAll('button:enabled')]
    .find(b => b.textContent.trim() === text)
  const radio = (id, side) => document.querySelector('input[aria-label="将标签 ' + id + ' 选为' + side + '"]')
  await waitFor(() => document.querySelector('nav [aria-current="page"]')?.textContent.includes('配置文件')
    && document.querySelector('main .param-guide')
    && button('导入配置文件'))
  button('Edge 标签页').click()
  await waitFor(() => radio(3, '新版'))
  if (button('绑定标签页')) throw Error()
  radio(2, '旧版').click()
  await waitFor(() => radio(2, '新版').disabled)
  radio(3, '新版').click()
  await waitFor(() => button('绑定标签页'))
  button('刷新列表').click()
  await waitFor(() => document.querySelector('.tabs .tab-number')?.textContent === '#3' && button('交换'))
  if (!radio(2, '旧版').checked || !radio(3, '新版').checked) throw Error()
  button('交换').click()
  await waitFor(() => radio(3, '旧版').checked && radio(2, '新版').checked)
  button('绑定标签页').click()
  await waitFor(() => button('探测页面') && button('解除绑定'))
  await fetch('/api/self-test/pass', { method: 'POST' })
})().catch(() => fetch('/api/self-test/fail', { method: 'POST' }))
