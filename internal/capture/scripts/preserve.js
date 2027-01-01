function () {
  const roots = [document], scroll = [], sheets = [];
  // Constructed stylesheets do not create DOM nodes. Keep the reserved
  // scrollbar gutter, and guard against replacing a site's own styles.
  const sheet = new CSSStyleSheet();
  sheet.replaceSync('*{scrollbar-color:transparent transparent!important;caret-color:transparent!important}*::-webkit-scrollbar-thumb,*::-webkit-scrollbar-track,*::-webkit-scrollbar-corner{background:transparent!important;border-color:transparent!important;box-shadow:none!important}');
  const restore = () => {
    let ok = true;
    for (const [e, x, y] of [...scroll].reverse()) {
      if (!e.isConnected) { ok = false; continue; }
      if (e.scrollLeft !== x || e.scrollTop !== y)
        e.scrollTo({left:x, top:y, behavior:'instant'});
    }
    for (const root of sheets)
      root.adoptedStyleSheets = root.adoptedStyleSheets.filter(s => s !== sheet);
    return ok && scroll.every(([e,x,y]) => e.scrollLeft === x && e.scrollTop === y);
  };
  try {
    for (const root of roots) {
      for (const el of root.querySelectorAll('*')) {
        if (el.shadowRoot) roots.push(el.shadowRoot);
        if (el === document.scrollingElement || el.scrollWidth > el.clientWidth || el.scrollHeight > el.clientHeight)
          scroll.push([el,el.scrollLeft,el.scrollTop]);
      }
      root.adoptedStyleSheets = [...root.adoptedStyleSheets, sheet];
      sheets.push(root);
    }
    return {restore, count:scroll.length};
  } catch (err) {
    restore();
    throw err;
  }
}
