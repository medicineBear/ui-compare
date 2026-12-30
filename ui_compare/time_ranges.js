({mode, name}) => {
  // 仅标记单个文本节点内合法的 24 小时时间，不改写 textContent 或输入值。
  if (!globalThis.Highlight || !globalThis.CSS?.highlights) return false;
  const clock = /(?<![0-9:])(?:[01]?\d|2[0-3]):[0-5]\d:[0-5]\d(?![0-9:])/g;
  const marks = new Highlight();
  function visit(root) {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (node.nodeType === 1) {
        if (node.shadowRoot) visit(node.shadowRoot);
        continue;
      }
      if (!node.data.includes(':') ||
          node.parentElement?.closest('script,style,noscript,textarea,select,[contenteditable]')) continue;
      for (const match of node.data.matchAll(clock)) {
        const end = match.index + match[0].length;
        const range = document.createRange();
        range.setStart(node, mode === 'seconds' ? end - 2 : match.index);
        range.setEnd(node, end);
        marks.add(range);
      }
    }
  }
  visit(document);
  CSS.highlights.set(name, marks);
  return true;
}
