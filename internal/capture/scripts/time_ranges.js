({mode, name, dates = false, rules = []}, collect = null) => {
  // 仅创建文本范围。规则中的用户文字按字面匹配，不能执行正则或脚本。
  if (!collect && (!globalThis.Highlight || !globalThis.CSS?.highlights)) return false;
  const clock = /(?<![0-9:])(?:[01]?\d|2[0-3]):[0-5]\d:[0-5]\d(?![0-9:])/g;
  const date = /(?<!\d)(?:\d{4}([-/.])(?:0?[1-9]|1[0-2])\1(?:0?[1-9]|[12]\d|3[01])|\d{4}年(?:0?[1-9]|1[0-2])月(?:0?[1-9]|[12]\d|3[01])日)(?!\d)/g;
  const values = {
    '{数字}': /^[0-9０-９]+/u,
    '{编号}': /^[a-zA-Z0-9０-９]+(?:[-_][a-zA-Z0-9０-９]+)*/u,
    '{日期}': new RegExp('^' + date.source)
  };
  const marks = collect ? null : new Highlight();
  const hits = new Set();
  function mark(node, start, end, id) {
    if (end <= start) return;
    const range = document.createRange();
    range.setStart(node, start);
    range.setEnd(node, end);
    if (collect) collect(range);
    else marks.add(range);
    if (id !== undefined) hits.add(id);
  }
  // class:/tag: 规则由 masks.js 按元素匹配，这里保留原编号并跳过。
  const selectors = rules.map((rule,i) => {
    if (rule.startsWith('class:') || rule.startsWith('tag:')) return null;
    const token = Object.keys(values).find(k=>rule.endsWith(k));
    const column = rule.startsWith('{列}');
    const prefix = column ? rule.slice(3).trim() :
      token ? rule.slice(0,-token.length).trim() : rule;
    return {id:i+1, prefix, column, value:values[token]};
  }).filter(Boolean);
  const columnRules = selectors.filter(r=>r.column);
  const columns = new WeakMap();
  function columnIndex(cell) {
    const table=cell.closest('table');
    if (!table) return null;
    if (!columns.has(table)) {
      const indices=new Map();
      const header = table.tHead?.rows[0] || table.rows[0];
      if (header && (!table.tHead || table.tHead.rows.length===1)
          && Array.from(table.rows).every(row=>Array.from(row.cells).every(c=>c.colSpan===1 && c.rowSpan===1))) {
        for (const rule of columnRules) {
          const matched=Array.from(header.cells).filter(c=>
            (table.tHead || c.tagName==='TH') && c.textContent.trim()===rule.prefix);
          if (matched.length===1) indices.set(matched[0].cellIndex,rule.id);
        }
      }
      columns.set(table,indices);
    }
    if (cell.parentElement===table.rows[0] || cell.closest('thead,tfoot') || cell.colSpan!==1 || cell.rowSpan!==1) return null;
    return columns.get(table).get(cell.cellIndex);
  }
  function afterPrefix(node, offset, rule) {
    const rest=node.data.slice(offset);
    const gap=rest.match(/^\s*[:：]?\s*/u)[0].length;
    const m=rest.slice(gap).match(rule.value);
    if (m && (m[0].match(/[0-9０-９]/u))) {
      mark(node,offset+gap,offset+gap+m[0].length,rule.id);
    }
  }
  function visit(root) {
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | NodeFilter.SHOW_ELEMENT);
    let previous=null;
    for (let node = walker.nextNode(); node; node = walker.nextNode()) {
      if (node.nodeType === 1) {
        if (node.shadowRoot) visit(node.shadowRoot);
        continue;
      }
      const text=node.data, parent=node.parentElement;
      if (!text.trim() || parent?.closest('script,style,noscript,textarea,select,[contenteditable]')) continue;
      if (mode !== 'off' && text.includes(':')) {
        for (const m of text.matchAll(clock)) {
          const end=m.index+m[0].length;
          mark(node,mode==='seconds'?end-2:m.index,end);
        }
      }
      if (dates) for (const m of text.matchAll(date)) mark(node,m.index,m.index+m[0].length,0);
      for (const rule of selectors) {
        if (rule.column) continue;
        const {prefix}=rule;
        if (!prefix) continue;
        for (let i=text.indexOf(prefix); i!==-1; i=text.indexOf(prefix,i+prefix.length)) {
          if (rule.value) afterPrefix(node,i+prefix.length,rule);
          else mark(node,i,i+prefix.length,rule.id);
        }
        // 相邻的标签和值（例如两个 span 或同一行中的 th 与 td）。
        if (rule.value && previous && parent && previous.parentElement &&
            (previous.parentElement===parent ||
             previous.parentElement.nextElementSibling===parent ||
             previous.parentElement===parent.parentElement ||
             previous.parentElement.parentElement===parent)) {
          const label=previous.data.trim();
          if (label===prefix || label.replace(/\s*[:：]$/u,'')===prefix)
            afterPrefix(node,0,rule);
        }
      }
      if (columnRules.length) {
        const cell=parent?.closest('td');
        const id=cell && columnIndex(cell);
        if (id) mark(node,0,text.length,id);
      }
      previous=node;
    }
  }
  visit(document);
  if (!collect) CSS.highlights.set(name,marks);
  return {hits:Array.from(hits)};
}
