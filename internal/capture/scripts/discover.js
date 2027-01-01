(scope = null, summary = false, structural = false) => {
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
    let sel = !structural && choices.find(unique);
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
  let password = false;
  function shown(e) {
    for (let a=e; a; a=a.parentElement || a.getRootNode().host) {
      const s=getComputedStyle(a);
      if (s.opacity==='0' || s.contentVisibility==='hidden') return false;
    }
    return true;
  }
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
    let visible=!!(w && h && e.getClientRects().length &&
      s.visibility!=='hidden' && s.visibility!=='collapse');
    if (summary && e.localName==='input' && e.type==='password' && visible && shown(e))
      password=true;
    if (s.position==='sticky' || s.position==='fixed') sticky.push(e);
    if (isFrame) {
      frames.push(summary ? null : {...identity(e),selector:anchor(e),visible});
      continue;
    }
    const permits = v => /^(auto|scroll|overlay)$/.test(v) ||
      (isRoot && v!=='hidden' && v!=='clip');
    const axes=(sw>w && permits(s.overflowX) ? 'x' : '')+
      (sh>h && permits(s.overflowY) ? 'y' : '');
    if (!axes) continue;
    if (visible) visible=shown(e);
    const identityFields = summary ? {} : {...identity(e),selector:anchor(e)};
    const item = {...identityFields,axes,visible,
      kind:isRoot?'document':'element',viewport:[w,h],extent:[sw,sh],
      insets:[0,0,0,0],virtual:e.getAttribute('aria-rowcount')==='-1' ||
      /virtual|infinite-scroll/i.test(e.getAttribute('class') || '')};
    regions.push(item);
    owners.set(e,item);
  }
  // 表头和冻结列可能由多个独立的 sticky 单元格拼成。
  // 同一边界、同一厚度的可见片段按区间求并集，重叠部分只算一次。
  const bands = new Map();
  const parent = e => e.parentElement || e.getRootNode().host;
  for (const e of sticky) {
    const s=getComputedStyle(e);
    let owner=s.position==='fixed' ? root : parent(e);
    while (owner && !owners.has(owner)) owner=parent(owner);
    if (!owner || !owners.has(owner)) continue;
    if (s.visibility==='hidden' || s.visibility==='collapse' || !e.getClientRects().length) continue;
    const item=owners.get(owner);
    const [w,h]=item.viewport, b=e.getBoundingClientRect();
    const outer=owner.getBoundingClientRect();
    const x=owner===root ? 0 : outer.left+owner.clientLeft;
    const y=owner===root ? 0 : outer.top+owner.clientTop;
    const edges=[b.left-x,b.top-y,x+w-b.right,y+h-b.bottom];
    for (const [i,k] of ['left','top','right','bottom'].entries()) {
      const offset=parseFloat(s[k]);
      const depth=i%2 ? b.height : b.width;
      const start=Math.round(edges[i]), end=Math.round(edges[i]+depth);
      if (!Number.isFinite(offset) || Math.abs(edges[i]-offset)>=2 || start < -1 ||
          depth<=0 || end<=0 || depth>=(i%2?h:w)/2 || end>=(i%2?h:w)) continue;
      const lo=i%2 ? b.left-x : b.top-y;
      const hi=i%2 ? b.right-x : b.bottom-y;
      const length=i%2 ? w : h;
      if (lo>=length || hi<=0) continue;
      if (!bands.has(item)) bands.set(item,new Map());
      const groups=bands.get(item), key=[i,start,end].join('/');
      if (!groups.has(key)) groups.set(key,{i,start,end,length,spans:[]});
      groups.get(key).spans.push([Math.max(0,lo),Math.min(length,hi)]);
    }
  }
  for (const [item,groups] of bands) {
    for (const {i,start,end,length,spans} of [...groups.values()].sort((a,b)=>a.start-b.start)) {
      if (start>item.insets[i]+1) continue;
      let covered=0, right=0;
      for (const [lo,hi] of spans.sort((a,b)=>a[0]-b[0])) {
        covered+=Math.max(0,hi-Math.max(lo,right));
        right=Math.max(right,hi);
      }
      // 小按钮和零散悬浮控件不构成固定行列。
      if (covered>=0.8*length) item.insets[i]=Math.max(item.insets[i],end);
    }
  }
  if (summary) return {
    ready:document.readyState==='complete', password, hosts:frames.length,
    display:{width:innerWidth,height:innerHeight,dpr:devicePixelRatio,
      scale:visualViewport?.scale || 1,language:navigator.language,
      dark:matchMedia('(prefers-color-scheme: dark)').matches},
    regions:regions.slice(0,500), truncated:regions.length>500,
  };
  return {frames,regions};
}
