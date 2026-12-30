({selector, expected}) => {
  const query = selector || 'dialog[open],[role="dialog"],[role="alertdialog"],[aria-modal="true"]';
  const visible = e => {
    const b = e.getBoundingClientRect();
    return e.checkVisibility({opacityProperty:true, visibilityProperty:true}) &&
      b.width > 0 && b.height > 0 && b.right > 0 && b.bottom > 0 &&
      b.left < innerWidth && b.top < innerHeight;
  };
  const candidates = [...document.querySelectorAll(query)].filter(visible);
  // 嵌套时只保留最内层。多个独立弹窗没有可靠的业务顺序。
  const roots = candidates.filter(e => !candidates.some(other => e!==other && e.contains(other)));
  if (roots.length > 1) return expected ? false : {};
  const root = roots[0] || null;
  const label = root ? readLabel(root) : '';
  if (!expected) return {root, label};
  return expected.root === root && expected.label === label;
  function readLabel(e) {
    const ids = (e.getAttribute('aria-labelledby') || '').split(/\s+/).filter(Boolean);
    return (ids.map(id => document.getElementById(id)?.innerText || '').join(' ').trim()
      || e.getAttribute('aria-label') || e.getAttribute('title') || '').trim();
  }
}
