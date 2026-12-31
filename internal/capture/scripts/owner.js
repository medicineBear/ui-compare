function () {
  // Probe the owner in its parent document, even for out-of-process frames.
  const e = this;
  if (!e.isConnected || !['iframe', 'frame'].includes(e.localName)) return null;
  const b = e.getBoundingClientRect(), s = getComputedStyle(e);
  let hidden = !e.getClientRects().length || !b.width || !b.height ||
    !e.clientWidth || !e.clientHeight || s.visibility === 'hidden' || s.visibility === 'collapse';
  for (let a = e; a; a = a.parentElement || a.getRootNode().host) {
    const style = getComputedStyle(a);
    if (style.opacity === '0' || style.contentVisibility === 'hidden') hidden = true;
  }
  // A URL attribute is a loading hint only. Never return it or use it as authority.
  const src = (e.getAttribute('src') || '').trim();
  return {hidden, srcdoc:e.hasAttribute('srcdoc'), hasSrc:!!src,
    blankSrc:/^about:blank([?#]|$)/i.test(src), lazy:e.loading === 'lazy'};
}
