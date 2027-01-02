// Run the same read-only mask scripts as the desktop capture. Synthetic
// fixtures exercise geometry without requiring the browser integration test.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const rect = (left, top, width, height) => ({left, top, width, height, right:left+width, bottom:top+height});
const selectorLog = [];
const scope = () => ({
  items: [], texts: [],
  querySelectorAll(selector) {
    selectorLog.push(selector);
    if (selector === '[') throw Error('invalid selector');
    return selector === '*' ? this.items : this.items.filter(e => e.selector === selector);
  }
});
const document = scope();
document.createRange = () => ({
  setStart(node, i) { this.node=node; this.i=i; },
  setEnd(node, j) { this.j=j; },
  selectNodeContents(e) { this.content=e; },
  getClientRects() {
    if (this.content) return this.content.contents;
    return [rect(this.i*5, this.node.y, (this.j-this.i)*5, 8)];
  }
});
document.createTreeWalker = root => {
  const nodes = [...root.items, ...root.texts];
  return {nextNode:() => nodes.shift()};
};
const env = vm.createContext({
  document, innerWidth:200, innerHeight:100, NodeFilter:{SHOW_ELEMENT:1,SHOW_TEXT:4},
  getComputedStyle:e=>e.style,
});
function script(name) {
  return vm.runInContext(fs.readFileSync(path.join(__dirname,'../internal/capture/scripts',name+'.js'),'utf8'),env);
}
const probe = script('masks'), ranges = script('time_ranges'), locate = script('locate');
const run = (mode='off', rules=[], required=[], dates=false, defaults=false) => JSON.parse(JSON.stringify(
  probe({ignoreTime:mode,defaultMasks:defaults,valueMasks:{rules,dates},required},ranges,locate)
));
function node(root, tag, bounds, selector, sensitive=false, classes=[]) {
  const item = {
    localName:tag, nodeType:1, selector, type:'text', style:{}, childNodes:[], contents:[],
    classList:{contains:name => classes.includes(name)},
    getAttribute:k=>k==='autocomplete' ? item.autocomplete : null,
    getClientRects:()=>bounds, matches:()=>sensitive || ['input','textarea','select'].includes(tag),
  };
  Object.defineProperty(item, 'value', {get(){throw Error('do not read input values')}});
  root.items.push(item);
  return item;
}
const field=node(document,'input',[rect(-4,2,50,12)],'.field',false,['field']);
const anchor=node(document,'span',[rect(90,80,120,40)],'.anchor');
const panel=node(document,'div',[],'.host');
panel.shadowRoot=scope();
panel.shadowRoot.children=[];
node(panel.shadowRoot,'textarea',[rect(20,22,40,12)],'.shadow-input');
const wrapper=node(panel.shadowRoot,'div',[],'.wrapper',true);
wrapper.childNodes.push({});
wrapper.contents=[rect(0,34,70,8)];
node(document,'select',[rect(0,150,40,12)],'.offscreen');
node(document,'span',[rect(0,190,40,12)],'.anchor-2');
node(panel.shadowRoot,'span',[rect(150,50,40,12)],'.anchor-2');
node(document,'div',[rect(10,10,20,10)],'.order-row',false,['order-row','extra']);
node(document,'button',[rect(60,10,20,10)],'.button');
node(document,'iframe',[rect(100,10,20,10)],'.frame');
node(panel.shadowRoot,'button',[rect(100,70,30,10)],'.shadow-button',false,['shadow-row']);
document.texts.push({data:'09:15:03 SO-123 2026-12-30',y:52});
panel.shadowRoot.texts.push({data:'synthetic-only',y:68});
assert.equal(locate('.shadow-input'), panel.shadowRoot.items[0]);
assert.equal(locate('.anchor-2'), null);
assert.equal(locate('.host >> css=.anchor-2'), panel.shadowRoot.items[2]);
assert.equal(locate('.host >> css=.anchor'), null);

const bare = run();
assert.equal(bare.ok,true);
assert.deepEqual(bare.rects,[]);
assert.deepEqual(bare.hits,[]);
const defaults = run('off',[],[],false,true);
assert.equal(defaults.ok,true);
assert.deepEqual(defaults.rects,[[0,2,46,14],[20,22,60,34],[0,34,70,42]]);
assert.deepEqual(defaults.hits,[]);
const ruleOnly = run('off',['tag:input']);
assert.deepEqual(ruleOnly.rects,[[0,2,46,14]]);
assert.deepEqual(ruleOnly.hits,[1]);
selectorLog.length=0;
const rules=[
  'SO-{数字}','class:order-row','tag:button','tag:iframe','tag:input','class:shadow-row',
  'class:field','tag:select','class:missing','tag:absent','synthetic-only','missing'
];
const masked = run('seconds',rules,['.anchor','.host >> css=.anchor-2'],true);
assert.equal(masked.ok,true);
assert.deepEqual(masked.rects,[
  [0,2,46,14],[10,10,30,20],[60,10,80,20],[100,10,120,20],
  [100,70,130,80],
  [90,80,200,100],[150,50,190,62],
  [0,68,70,76],[30,52,40,60],[80,52,130,60],[60,52,75,60]
]);
assert.deepEqual(masked.hits,[0,1,2,3,4,5,6,7,8,11]);
assert.doesNotMatch(JSON.stringify(masked),/order-row|shadow-row|iframe|button|class:|tag:|synthetic|09:15|2026|SO-|anchor|missing|absent|数字/);
const maskedDefaults = run('seconds',rules,['.anchor','.host >> css=.anchor-2'],true,true);
assert.equal(maskedDefaults.ok,true);
assert.deepEqual(maskedDefaults.rects,[
  [0,2,46,14],[10,10,30,20],[60,10,80,20],[100,10,120,20],
  [20,22,60,34],[0,34,70,42],[100,70,130,80],
  [90,80,200,100],[150,50,190,62],
  [0,68,70,76],[30,52,40,60],[80,52,130,60],[60,52,75,60]
]);
assert.deepEqual(maskedDefaults.hits,masked.hits);
const upper = run('off',['tag:BUTTON']);
assert.deepEqual(upper.hits,[1]);
assert.ok(upper.rects.some(r=>r[0]===60&&r[1]===10)&&upper.rects.some(r=>r[0]===100&&r[1]===70));
selectorLog.length=0;
const rejected = run('off',['class:.host','class:order-row:hover','tag:input[type=text]','tag:button > span','class:$(alert(1))','tag:']);
assert.deepEqual(rejected,bare);
assert.ok(selectorLog.length>0 && selectorLog.every(s=>s==='*'));
assert.deepEqual(run('time').rects.at(-1),[0,52,40,60]);
for (const selector of ['.absent','.anchor-2','[']) {
  assert.deepEqual(run('off',[],[selector]),{ok:false,reason:'anchor'});
}
field.type='password';
assert.deepEqual(run(),{ok:false,reason:'password'});
assert.deepEqual(run('off',[],[],false,true),{ok:false,reason:'password'});
field.type='text';
field.autocomplete='section-login one-time-code';
assert.deepEqual(run(),{ok:false,reason:'password'});
assert.deepEqual(run('off',[],[],false,true),{ok:false,reason:'password'});
field.autocomplete='';
anchor.getClientRects=()=>[rect(NaN,1,5,6)];
assert.deepEqual(run('off',[],['.anchor']),{ok:false,reason:'unavailable'});
wrapper.contents=Array(20001).fill(rect(1,1,5,5));
assert.equal(run().ok,true);
assert.deepEqual(run('off',[],[],false,true),{ok:false,reason:'limit'});
console.log('Read-only mask geometry, shadow roots, login and fail-closed checks passed');
