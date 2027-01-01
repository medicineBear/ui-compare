(() => {
  if (document.readyState !== 'complete' || document.fonts.status !== 'loaded') return false;
  const roots = [document];
  for (const root of roots) {
    for (const el of root.querySelectorAll('*')) {
      if (el.shadowRoot) roots.push(el.shadowRoot);
      if (el.localName !== 'img') continue;
      const b = el.getBoundingClientRect();
      if (b.width && b.height && b.right > 0 && b.bottom > 0 && b.left < innerWidth &&
          b.top < innerHeight && (!el.complete || !el.naturalWidth)) return false;
    }
  }
  return true;
})()
