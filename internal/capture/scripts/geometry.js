function (e = this) {
  // Work in CSS pixels. Every clipping box uses client dimensions, so classic
  // scrollbars are never part of the captured rectangle.
  if (!e.isConnected) throw Error('detached');
  const root = e === document.scrollingElement;
  const box = e.getBoundingClientRect(), style = getComputedStyle(e);
  const x = root ? 0 : box.left + e.clientLeft, y = root ? 0 : box.top + e.clientTop;
  const w = e.clientWidth, h = e.clientHeight;
  let l = Math.max(0, x), t = Math.max(0, y);
  let r = Math.min(innerWidth, x + w), d = Math.min(innerHeight, y + h);
  const corners = [];
  const px = (value, span) => value.endsWith('%') ? parseFloat(value) * span / 100 : parseFloat(value);
  for (let a = e; a; a = a.parentElement || a.getRootNode().host) {
    const s = getComputedStyle(a);
    // A translation has already been accounted for by getBoundingClientRect.
    if (s.transform !== 'none') {
      const m = new DOMMatrixReadOnly(s.transform);
      if (!m.is2D || m.a !== 1 || m.d !== 1 || m.b !== 0 || m.c !== 0) return {unsupported:true};
    }
    if (parseFloat(s.zoom || 1) !== 1 || (s.rotate && s.rotate !== 'none') ||
        (s.scale && s.scale !== 'none') || (s.perspective && s.perspective !== 'none')) {
      return {unsupported:true};
    }
    const q = a.getBoundingClientRect();
    const ax = q.left + a.clientLeft, ay = q.top + a.clientTop;
    const clipX = s.overflowX !== 'visible', clipY = s.overflowY !== 'visible';
    if ((clipX && clipY) || a.localName === 'iframe' || a.localName === 'frame') {
      for (const [v, dy] of [['Top', 1], ['Bottom', -1]]) {
        for (const [u, dx] of [['Left', 1], ['Right', -1]]) {
          const [rx, ry = rx] = s['border' + v + u + 'Radius'].split(' ');
          const bx = parseFloat(s['border' + u + 'Width']), by = parseFloat(s['border' + v + 'Width']);
          const radiusX = Math.min(px(rx, q.width), q.width / 2) - bx;
          const radiusY = Math.min(px(ry, q.height), q.height / 2) - by;
          if (radiusX > 0 && radiusY > 0) corners.push([
            dx === 1 ? q.left + bx : q.right - bx, dy === 1 ? q.top + by : q.bottom - by,
            dx, dy, radiusX, radiusY,
          ]);
        }
      }
    }
    if (a === e) continue;
    if (clipX) { l = Math.max(l, ax); r = Math.min(r, ax + a.clientWidth); }
    if (clipY) { t = Math.max(t, ay); d = Math.min(d, ay + a.clientHeight); }
  }
  const gutter = root ? [innerWidth - w, innerHeight - h] : [
    Math.max(0, e.offsetWidth - w - parseFloat(style.borderLeftWidth) - parseFloat(style.borderRightWidth)),
    Math.max(0, e.offsetHeight - h - parseFloat(style.borderTopWidth) - parseFloat(style.borderBottomWidth)),
  ];
  return {x, y, w, h, l, t, r, d, corners, gutter, sx:e.scrollLeft, sy:e.scrollTop,
    width:e.scrollWidth, height:e.scrollHeight, rtl:style.direction === 'rtl'};
}
