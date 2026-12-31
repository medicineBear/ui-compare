({selector, expected, manual, diagnose}) => {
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
  function describe(e) {
    const rect=e.getBoundingClientRect();
    const reason = manual ? '手动点选' : selector ? '指定选择器' :
      e.localName==='dialog' && e.hasAttribute('open') ? 'dialog[open]' :
      ['dialog','alertdialog'].includes(e.getAttribute('role')) ? 'role='+e.getAttribute('role') : 'aria-modal=true';
    return {reason,tag:e.localName, width:Math.round(rect.width),height:Math.round(rect.height),
      label:readLabel(e).replace(/\s+/g,' ').slice(0,80),
      frames:e.querySelectorAll('iframe,frame').length+(e.localName==='iframe'?1:0)};
  }
  if (diagnose) return {count:roots.length,items:roots.slice(0,5).map(describe)};
  if (manual) {
    if (!manual.isConnected || !visible(manual)) return expected ? false : {};
    const label=readLabel(manual);
    if (!expected) return {root:manual,label,details:describe(manual),roots};
    return expected.root===manual && expected.label===label &&
      expected.roots.length===roots.length && roots.every(n=>expected.roots.includes(n));
  }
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
