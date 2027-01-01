({ignoreTime, valueMasks, required}, textRanges, locate) => {
  // Keep all business values in the approved document. No DOM, styles,
  // selections, input values or user events are changed by this probe.
  const width = innerWidth, height = innerHeight, rects = [];
  const scopes = [document];
  const limit = Symbol(), password = Symbol();
  function collect(target) {
    for (const b of target.getClientRects()) {
      if (![b.left, b.top, b.right, b.bottom].every(Number.isFinite)) throw Error();
      const x = Math.max(0, b.left), y = Math.max(0, b.top);
      const r = Math.min(width, b.right), d = Math.min(height, b.bottom);
      if (x >= r || y >= d) continue;
      if (rects.length >= 20000) throw limit;
      rects.push([x, y, r, d]);
    }
  }

  const covered = new Set();
  function protect(e) {
    if (covered.has(e)) return;
    covered.add(e);
    collect(e);
    if (e.childNodes.length) {
      // A private container may use display:contents or have overflow.
      const contents = document.createRange();
      contents.selectNodeContents(e);
      collect(contents);
    }
    if (e.shadowRoot) {
      for (const child of e.shadowRoot.children) protect(child);
    }
  }
  function sensitive(e) {
    if (e.localName !== 'input') return false;
    const type = (e.getAttribute('autocomplete') || '').toLowerCase();
    if (e.type !== 'password' && !/(^|\s)(current-password|new-password|one-time-code)(\s|$)/.test(type))
      return false;
    const s = getComputedStyle(e);
    return s.visibility !== 'hidden' && s.visibility !== 'collapse' &&
      Array.from(e.getClientRects()).some(b => b.width > 0 && b.height > 0);
  }
  try {
    for (const root of scopes) {
      for (const e of root.querySelectorAll('*')) {
        if (e.shadowRoot) scopes.push(e.shadowRoot);
        if (sensitive(e)) throw password;
        if (e.matches('input,textarea,select,[contenteditable],[data-private]')) protect(e);
      }
    }
    for (const selector of required) {
      let target;
      try { target = locate(selector, scopes); } catch { return {ok:false, reason:'anchor'}; }
      if (!target) return {ok:false, reason:'anchor'};
      protect(target);
    }
    let hits = [];
    if (ignoreTime !== 'off' || valueMasks.dates || valueMasks.rules.length) {
      const result = textRanges({mode:ignoreTime, ...valueMasks}, collect);
      if (!result) return {ok:false};
      hits = result.hits.sort((a, b) => a - b);
    }
    return {ok:true, width, height, rects, hits};
  } catch (reason) {
    return {ok:false, reason:reason === limit ? 'limit' : reason === password ? 'password' : 'unavailable'};
  }
}
