// A small DOM double for exercising the actual browser probe without starting Edge.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const code = fs.readFileSync(path.join(__dirname, '../internal/capture/scripts/discover.js'), 'utf8');
function scope(host) {
  return {
    host, nodes: [],
    querySelectorAll(selector) {
      if (selector === '*') return this.nodes;
      if (selector.startsWith('.')) return this.nodes.filter(e => e.classList.includes(selector.slice(1)));
      return this.nodes.filter(e => e.localName === selector);
    }
  };
}
const document = scope();
function add(tag, parent, w, h, sw=w, sh=h, attrs={}, style={}, tree=document) {
  const e = {
    localName:tag, parentElement:parent, classList:attrs.class?.split(' ') || [], id:attrs.id,
    getRootNode:()=>tree, getAttribute:k=>attrs[k] || null, getClientRects:()=>[{}],
    clientWidth:w, clientHeight:h, scrollWidth:sw, scrollHeight:sh,
    clientTop:0, clientLeft:0,
    getBoundingClientRect:()=>({top:0,left:0,bottom:h,right:w,width:w,height:h}),
    style:{overflowX:'visible',overflowY:'visible',position:'static',top:'auto',left:'auto',bottom:'auto',right:'auto',...style}
  };
  tree.nodes.push(e);
  return e;
}
const root=document.scrollingElement=add('html',null,1280,900,1280,1800);
add('iframe',root,900,680);
const grid=add('article',root,840,620,2440,1900,{id:'dynamic123456',class:'grid'},{overflowX:'auto',overflowY:'scroll'});
add('header',grid,840,100,840,100,{}, {position:'sticky',top:'0px'});
add('aside',grid,40,1800,40,1800,{}, {position:'sticky',left:'0px'});
add('section',grid,200,100,300,500,{}, {overflowY:'hidden'});
const host=add('x-panel',root,200,100,200,100,{class:'panel'});
host.shadowRoot=scope(host);
add('div',null,100,100,300,100,{class:'wide'},{overflowX:'auto'},host.shadowRoot);
const probe=vm.runInNewContext(code,{document,getComputedStyle:e=>e.style,CSS:{escape:s=>s}});
const data=JSON.parse(JSON.stringify(probe()));
assert.equal(data.frames[0].selector,'iframe');
assert.deepEqual(data.regions.map(e=>e.axes),['y','xy','x']);
assert.equal(data.regions[1].selector,'.grid');
assert.deepEqual(data.regions[1].insets,[40,100,0,0]);
assert.equal(data.regions[2].selector,'.panel >> css=.wide');
console.log('DOM probe checks passed');
const linked=add('div',root,398,176,644,278,{'aria-labelledby':'dynamic-42424'},{overflowX:'auto',overflowY:'auto'});
document.getElementById=id=>id==='dynamic-42424'?{innerText:'已收款'}:null;
assert.equal(probe().regions.at(-1).label,'已收款');

// A dialog may itself scroll. Its background siblings must not be discovered.
const modal=add('dialog',root,500,360,500,700,{}, {overflowY:'auto'});
const childFrame=add('iframe',modal,400,220);
modal.querySelectorAll=()=>[childFrame];
const scoped=probe(modal);
assert.equal(scoped.regions.length,1);
assert.match(scoped.regions[0].selector, /dialog/);
assert.equal(scoped.frames.length,1);
const stateCode=fs.readFileSync(path.join(__dirname,'../internal/capture/scripts/dialog.js'),'utf8');
let visibleDialogs=[];
const select=vm.runInNewContext(stateCode,{
  document:{querySelectorAll:()=>visibleDialogs},innerWidth:1280,innerHeight:900
});
modal.checkVisibility=()=>true;
modal.contains=()=>false;
const empty=select({});
visibleDialogs=[modal];
assert.equal(select({expected:empty}),false);
const active=select({});
assert.equal(select({expected:active}),true);
visibleDialogs=[{...modal}];
assert.equal(select({expected:active}),false);
visibleDialogs.push(modal);
assert.equal(select({expected:active}),false);
modal.contains=e=>e===visibleDialogs[0];
assert.equal(select({}).root,visibleDialogs[0]);
visibleDialogs=[];
assert.equal(select({expected:active}),false);
console.log('Dialog isolation and transition checks passed');

// 仅比较时间值的范围，不把日期、周围文字、无效时间或普通 HH:mm 当成时钟。
const timeScript=fs.readFileSync(path.join(__dirname,'../internal/capture/scripts/time_ranges.js'),'utf8');
let extra=[];
const clockText={data:'同步 2026-12-30 09:13:01 已处理 9:25:56 / 12:00 / 24:01:03 / 11:77:09 / 15:10:65'};
const registry=new Map();
const timeProbe=vm.runInNewContext(timeScript,{
  CSS:{highlights:registry}, Highlight:Set, NodeFilter:{SHOW_TEXT:4,SHOW_ELEMENT:1},
  document:{
    createTreeWalker:()=>{const nodes=[clockText,...extra,{data:'08:09:12',parentElement:{closest:()=>true}}];return {nextNode:()=>nodes.shift()};},
    createRange:()=>({setStart(n,i){this.start=i;},setEnd(n,i){this.text=n.data.slice(this.start,i);}})
  }
});
for(const [mode,expected] of [['seconds',['01','56']],['time',['09:13:01','9:25:56']]]){
  assert.ok(timeProbe({name:'test',mode}));
  assert.deepEqual(Array.from(registry.get('test'),r=>r.text),expected);
}
console.log('Clock range checks passed');
const field={closest:()=>null};
const header={cells:[{textContent:'订单号',tagName:'TH',cellIndex:0,colSpan:1,rowSpan:1}]};
const table={rows:[header]};
const cell={closest:q=>q==='td'?cell:q==='table'?table:null,cellIndex:0,colSpan:1,rowSpan:1};
table.rows.push({cells:[cell]});
extra=[
  {data:'2026年1月2日 2026/01/03 2026.1.5 2026-13-30 金额 9900 SO-１２3 [a].*'},
  {data:'流水号：',parentElement:{nextElementSibling:field,closest:()=>null}},
  {data:'AB-123',parentElement:field},
  {data:'SE-999',parentElement:cell}
];
const options={name:'custom',mode:'off',dates:true,rules:['流水号{编号}','SO-{数字}','[a].*','{列}订单号','未出现{数字}']};
assert.deepEqual(Array.from(timeProbe(options).hits).sort(),[0,1,2,3,4]);
const matched=()=>Array.from(registry.get('custom'),r=>r.text);
assert.deepEqual(matched(),['2026-12-30','2026年1月2日','2026/01/03','2026.1.5','１２3','[a].*','AB-123','SE-999']);
cell.colSpan=2;
timeProbe({...options,dates:false,rules:['同步{日期}','{列}订单号']});
assert.deepEqual(matched(),['2026-12-30']);
// class:/tag: 规则按元素处理，文本匹配跳过但它们仍占据原编号。
extra=[{data:'class:order-row 业务日2026-12-30 tag:button',parentElement:{closest:()=>null}}];
const elementOptions={name:'element',mode:'off',dates:false,rules:['class:order-row','业务日{日期}','tag:button']};
assert.deepEqual(Array.from(timeProbe(elementOptions).hits),[2]);
assert.deepEqual(Array.from(registry.get('element'),r=>r.text),['2026-12-30']);
console.log('Custom mask checks passed');

// 诊断和手动点选共用同一节点身份，不能把相同位置的新节点当作原弹窗。
modal.hasAttribute=k=>k==='open';
modal.getAttribute=k=>k==='aria-label'?'机密诊断标题':null;
visibleDialogs=[modal];
const info=select({diagnose:true});
assert.equal(info.count,1);
assert.equal(info.items[0].width,500);
assert.equal(info.items[0].reason,'dialog[open]');
assert.equal(info.items[0].frames,1);
assert.equal(info.items[0].hasTitle,true);
assert.equal('label' in info.items[0],false);
assert.doesNotMatch(JSON.stringify(info),/机密诊断标题|label/);
modal.getAttribute=()=>null;
assert.equal(select({diagnose:true}).items[0].hasTitle,false);
visibleDialogs=[];
modal.isConnected=true;
const chosen=select({manual:modal});
assert.equal(chosen.details.reason,'手动点选');
assert.equal(select({manual:modal,expected:chosen}),true);
modal.isConnected=false;
assert.equal(select({manual:modal,expected:chosen}),false);
modal.isConnected=true;
visibleDialogs=[modal];
assert.equal(select({manual:modal,expected:chosen}),false);

const pickerCode=fs.readFileSync(path.join(__dirname,'../internal/capture/scripts/picker.js'),'utf8');
const listeners=new Map();
const pickerWindow={addEventListener(key,fn,{signal}){
  listeners.set(key,fn);
  signal.addEventListener('abort',()=>listeners.delete(key));
}};
const body={append(){}};
let removed=false;
const overlay={style:{},attachShadow:()=>({append(){}}),setAttribute(){},showPopover(){},remove(){removed=true;}};
const outside=add('div',body,720,560);
const inner=add('iframe',outside,420,230);
for(const node of [outside,inner]){
  node.matches=()=>false;
  node.isConnected=true;
}
let created=false;
const pick=vm.runInNewContext(pickerCode,{
  document:{body,createElement(){
    if (created) return {style:{}};
    created=true;
    return overlay;
  },querySelectorAll:()=>[],elementsFromPoint:()=>[overlay,inner,outside]},
  window:pickerWindow,AbortController,setTimeout,clearTimeout,getComputedStyle:e=>e.style
});
function fire(type,extra={}){
  let blocked=false;
  listeners.get(type)({type,clientX:10,clientY:80,button:0,preventDefault(){blocked=true;},stopImmediatePropagation(){},...extra});
  assert.ok(blocked);
}
const picked=pick('旧版');
fire('pointermove');
fire('keydown',{key:'Tab'});
fire('click');
assert.equal(picked.status,'picked');
assert.equal(picked.root,outside);
picked.dispose();
assert.ok(removed);
assert.equal(listeners.size,0);
created=false;
const reversed=pick('旧版');
fire('pointermove');
fire('keydown',{key:'Tab'});
fire('keydown',{key:'Tab',shiftKey:true});
fire('click');
assert.equal(reversed.status,'picked');
assert.equal(reversed.root,inner);
reversed.dispose();
assert.equal(listeners.size,0);
created=false;
const cancelled=pick('新版');
fire('keydown',{key:'Escape'});
assert.equal(cancelled.status,'cancelled');
cancelled.dispose();
assert.equal(listeners.size,0);
console.log('Dialog diagnosis and manual picker checks passed');

// 多个 sticky 单元格覆盖同一条边，包括双层表头、左右冻结列与交叉角。
const stickyGrid=add('section',root,400,200,800,500,{class:'stickyGrid'},{overflow:'auto',overflowX:'auto',overflowY:'auto'});
function cellAt(x,y,w,h,style){
  const cell=add('td',stickyGrid,w,h,w,h,{}, {position:'sticky',...style});
  cell.getBoundingClientRect=()=>({left:x,top:y,width:w,height:h,right:x+w,bottom:y+h});
}
for (let y=0;y<200;y+=20) {
  cellAt(0,y,60,20,{left:'0px'});
  cellAt(60,y,40,20,{left:'60px'});
  cellAt(350,y,50,20,{right:'0px'});
}
for (const y of [0,20]) for (let x=0;x<400;x+=100) cellAt(x,y,100,20,{top:y+'px'});
for (let i=0;i<10;i++) cellAt(0,180,50,20,{bottom:'0px'});
const stickyResult=probe().regions.find(r=>r.selector==='.stickyGrid');
assert.deepEqual(Array.from(stickyResult.insets),[100,40,50,0]);
console.log('Sticky row, column and intersecting cells passed');

// The desktop summary never reads labels, element identities or input values.
const env = {
  document, getComputedStyle:e=>e.style, innerWidth:1280, innerHeight:900,
  devicePixelRatio:2, visualViewport:{scale:1}, navigator:{language:'zh-CN'},
  matchMedia:()=>({matches:false})
};
document.readyState='complete';
document.getElementById=()=>{throw Error('read a label')};
const loginInput=add('input',root,120,24);
loginInput.type='password';
Object.defineProperty(loginInput,'value',{get(){throw Error('read input value')}});
const summary=vm.runInNewContext(code,env)(null,true);
assert.equal(summary.ready,true);
assert.equal(summary.password,true);
assert.equal(summary.display.width,1280);
assert.equal(summary.hosts,3);
assert.deepEqual(Array.from(summary.regions[1].insets),[40,100,0,0]);
assert.doesNotMatch(JSON.stringify(summary),/selector|label|dynamic|已收款|role|\.grid/);
const owner=vm.runInNewContext('('+fs.readFileSync(path.join(__dirname,'../internal/capture/scripts/owner.js'),'utf8')+')',env);
const offscreen=add('iframe',root,200,100,200,100,{src:'https://example.test/'});
offscreen.isConnected=true;
offscreen.hasAttribute=()=>false;
offscreen.getBoundingClientRect=()=>({top:4000,width:200,height:100});
assert.equal(owner.call(offscreen).hidden,false);
assert.equal(owner.call(offscreen).hasSrc,true);
assert.doesNotMatch(JSON.stringify(owner.call(offscreen)),/example/);
root.style.opacity='0';
assert.equal(owner.call(offscreen).hidden,true);
root.style.opacity='1';
offscreen.clientHeight=0;
assert.equal(owner.call(offscreen).hidden,true);
const blankCode=fs.readFileSync(path.join(__dirname,'../internal/capture/scripts/empty.js'),'utf8');
const blankDoc={URL:'about:blank',readyState:'complete',head:{attributes:[]},body:{attributes:[],textContent:''},
  documentElement:{childElementCount:2,attributes:[]}};
const isEmpty=()=>vm.runInNewContext(blankCode,{document:blankDoc});
assert.equal(isEmpty(),true);
blankDoc.body.textContent='data';
assert.equal(isEmpty(),false);
blankDoc.body.textContent='';
blankDoc.body.childElementCount=1;
assert.equal(isEmpty(),false);
console.log('Read-only summary and frame scope checks passed');
require('./masks.cjs');
