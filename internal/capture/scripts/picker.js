side => {
  // 独立顶层浮层截获点选。命中测试读取下方 DOM，不在业务节点上打标。
  const host = document.createElement('div');
  const modal = [...document.querySelectorAll('dialog:modal')].at(-1);
  const parent = modal || document.body;
  const layer = host.attachShadow({mode:'closed'});
  const box = document.createElement('div'), hint = document.createElement('div');
  layer.append(box, hint);
  host.style.cssText = 'all:initial!important;display:block!important;position:fixed!important;inset:0!important;margin:0!important;padding:0!important;border:none!important;width:100vw!important;height:100vh!important;max-width:none!important;max-height:none!important;background:transparent!important;pointer-events:auto!important;cursor:crosshair!important;z-index:2147483647!important;overflow:hidden!important';
  box.style.cssText = 'position:fixed;pointer-events:none;outline:3px solid #00d5b8;background:#00d5b81c;box-shadow:0 0 0 9999px #0b213555;display:none';
  hint.style.cssText = 'position:fixed;left:50%;transform:translateX(-50%);top:10px;padding:10px 16px;border-radius:8px;background:#113048;color:white;font:15px/1.6 sans-serif;pointer-events:none;width:max-content;max-width:90vw;text-align:center';
  const instructions = side + ' · 移到弹窗上，滚轮或 ↑↓ 调整层级，单击确认，Esc 取消';
  hint.textContent = instructions;
  const controller = new AbortController();
  let stack = [], index = 0, lastX, lastY, adjusted = false;
  const state = {
    root:null, status:'waiting',
    dispose() {
      controller.abort();
      host.remove();
      clearTimeout(timer);
    }
  };
  function show() {
    const target = stack[index];
    if (!target) {
      box.style.display = 'none';
      hint.textContent = instructions + ' · 请移到弹窗内容上';
      return;
    }
    const r = target.getBoundingClientRect();
    Object.assign(box.style,{display:'block',left:r.left+'px',top:r.top+'px',width:r.width+'px',height:r.height+'px'});
    hint.textContent = instructions + '  |  ' + target.localName + '  ' +
      Math.round(r.width)+' × '+Math.round(r.height)+'  ·  '+(index+1)+'/'+stack.length;
  }
  function move(e) {
    if (state.status !== 'waiting') return;
    const x=e.clientX, y=e.clientY;
    const leaf = document.elementsFromPoint(x,y).find(n=>n!==host);
    if (leaf!==stack[0] || lastX===undefined || Math.abs(lastX-x)+Math.abs(lastY-y)>4) {
      const old = adjusted && stack[index];
      stack=[];
      for(let n=leaf; n && n!==document.body && n!==document.documentElement; n=n.parentElement) {
        if(n.clientWidth && n.clientHeight) stack.push(n);
        if(n===modal) break;
      }
      const preferred = stack.findIndex(n=>n.matches('dialog[open],[role="dialog"],[role="alertdialog"],[aria-modal="true"]'));
      const floating = stack.findIndex(n=>['absolute','fixed'].includes(getComputedStyle(n).position));
      adjusted = Boolean(old && stack.includes(old));
      index = adjusted ? stack.indexOf(old) : Math.max(0,preferred>=0 ? preferred : floating);
      lastX=x; lastY=y;
    }
    hint.style.top = y<85 ? 'auto' : '10px';
    hint.style.bottom = y<85 ? '10px' : 'auto';
    show();
  }
  function adjust(delta) {
    adjusted=true;
    index=Math.max(0,Math.min(stack.length-1,index+delta));
    show();
  }
  function intercept(e) {
    e.preventDefault();
    e.stopImmediatePropagation();
    if (state.status!=='waiting') return;
    if (e.type==='keydown') {
      if (e.key==='Escape') state.status='cancelled';
      if (e.key==='ArrowUp') adjust(1);
      if (e.key==='ArrowDown') adjust(-1);
    } else if(e.type==='wheel') {
      move(e);
      adjust(e.deltaY<0 ? 1 : -1);
    } else if(e.type==='pointermove' || e.type==='click') {
      move(e);
      if(e.type==='click' && e.button===0 && stack[index]?.isConnected) {
        state.root=stack[index];
        state.status='picked';
      }
    }
  }
  const timer=setTimeout(()=>{state.status='cancelled';state.dispose();},120000);
  try {
    host.setAttribute('popover','manual');
    parent.append(host);
    host.showPopover();
    if (document.activeElement?.matches('iframe,frame')) {
      host.tabIndex=-1;
      host.focus({preventScroll:true});
    }
    for (const type of ['pointermove','pointerdown','pointerup','mousedown','mouseup','click','dblclick','contextmenu','wheel','keydown','keyup']) {
      window.addEventListener(type,intercept,{capture:true,passive:false,signal:controller.signal});
    }
    return state;
  } catch (err) {
    state.dispose();
    throw err;
  }
}
