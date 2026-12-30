(scope = null) => {
  // 一次读取当前文档的开放 DOM，不触发滚动、点击或业务事件。
  const root = document.scrollingElement;
  const all = [];
  function visit(scope) {
    for (const e of scope.querySelectorAll('*')) {
      all.push(e);
      if (e.shadowRoot) visit(e.shadowRoot);
    }
  }
  if (scope) all.push(scope);
  visit(scope || document);
  if (scope?.shadowRoot) visit(scope.shadowRoot);
  const attrs = ['data-testid', 'data-test', 'data-component-code', 'data-region', 'data-qa'];
  const token = v => v && /^[a-zA-Z_][a-zA-Z0-9_-]{0,63}$/.test(v)
    && !/\d{4}|[0-9a-f]{8}|^(?:dynamic|generated|ext-gen|ember|react-|ng-)/i.test(v);
  function anchor(e) {
    const scope = e.getRootNode();
    const unique = s => scope.querySelectorAll(s).length === 1;
    const choices = [];
    for (const k of [...attrs, 'name', 'role']) {
      const v = e.getAttribute(k);
      if (token(v)) choices.push('['+k+'="'+v+'"]');
    }
    if (token(e.id)) choices.push('#'+e.id);
    for (const c of e.classList) if (token(c)) choices.push('.'+c);
    const tag = e.localName;
    if (['iframe','frame','html','body'].includes(tag)) choices.push(tag);
    let sel = choices.find(unique);
    if (!sel) {
      const parts = [];
      for (let n=e; n; n=n.parentElement) {
        let index = 1;
        for (let p=n.previousElementSibling;p;p=p.previousElementSibling)
          if (p.localName===n.localName) index++;
        parts.unshift(CSS.escape(n.localName)+':nth-of-type('+index+')');
      }
      sel = parts.join(' > ');
    }
    return scope.host ? anchor(scope.host)+' >> css='+sel : sel;
  }
  const frames = [], regions = [], sticky = [];
  const owners = new Map();
  function identity(e) {
    const k = attrs.find(a => token(e.getAttribute(a)));
    // aria-labelledby 的 ID 常由低代码组件动态生成，只用引用的可见标签配对。
    const ids = (e.getAttribute('aria-labelledby') || '').trim().split(/\s+/).filter(Boolean);
    const linked = ids.map(id => e.getRootNode().getElementById(id)?.innerText || '').join(' ').trim();
    return {
      key: k ? e.getAttribute(k) : '',
      label: (linked || e.getAttribute('aria-label') || e.getAttribute('title') || '').trim().slice(0,128),
      role: e.getAttribute('role') || '',
    };
  }
  for (const e of all) {
    const isRoot = e===root;
    const isFrame = e.localName==='iframe' || e.localName==='frame';
    const w=e.clientWidth, h=e.clientHeight, sw=e.scrollWidth, sh=e.scrollHeight;
    const s=getComputedStyle(e);
    const visible=!!(w && h && e.getClientRects().length &&
      s.visibility!=='hidden' && s.visibility!=='collapse');
    if (isFrame) frames.push({...identity(e),selector:anchor(e),visible});
    if (s.position==='sticky' || s.position==='fixed') sticky.push(e);
    const permits = v => /^(auto|scroll|overlay)$/.test(v) ||
      (isRoot && v!=='hidden' && v!=='clip');
    const axes=(sw>w && permits(s.overflowX) ? 'x' : '')+
      (sh>h && permits(s.overflowY) ? 'y' : '');
    if (!axes) continue;
    const item = {...identity(e),selector:anchor(e),axes,visible,
      kind:isRoot?'document':'element',viewport:[w,h],extent:[sw,sh],
      insets:[0,0,0,0],virtual:e.getAttribute('aria-rowcount')==='-1' ||
      /virtual|infinite-scroll/i.test(e.getAttribute('class') || '')};
    regions.push(item);
    owners.set(e,item);
  }
  // 只扣除占据整条边的大块吸附区，不把浮动小按钮视作冻结列。
  const parent = e => e.parentElement || e.getRootNode().host;
  for (const e of sticky) {
    const s=getComputedStyle(e);
    let owner=s.position==='fixed' ? root : parent(e);
    while (owner && !owners.has(owner)) owner=parent(owner);
    if (!owner || !owners.has(owner)) continue;
    const item=owners.get(owner);
    const [w,h]=item.viewport, b=e.getBoundingClientRect();
    const outer=owner.getBoundingClientRect();
    const x=owner===root ? 0 : outer.left+owner.clientLeft;
    const y=owner===root ? 0 : outer.top+owner.clientTop;
    const edges=[b.left-x,b.top-y,x+w-b.right,y+h-b.bottom];
    for (const [i,k] of ['left','top','right','bottom'].entries()) {
      const along = i%2 ? b.width>=0.8*w : b.height>=0.8*h;
      const depth = i%2 ? b.height : b.width;
      if (s[k]!=='auto' && along && depth>0 && depth<(i%2?h:w)/2 && Math.abs(edges[i])<2)
        item.insets[i]=Math.max(item.insets[i],Math.round(depth));
    }
  }
  return {frames,regions};
}
