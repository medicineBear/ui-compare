"""逐层计算 CSS 像素边界，裁除重复的固定行列。"""

import math

from ui_compare.errors import StopRun

MEASURE = """e => {
 const root=e===document.scrollingElement, b=e.getBoundingClientRect();
 const x=root?0:b.left+e.clientLeft, y=root?0:b.top+e.clientTop;
 const w=e.clientWidth,h=e.clientHeight;
 const corners=[];
 let l=Math.max(0,x), t=Math.max(0,y), r=Math.min(innerWidth,x+w), d=Math.min(innerHeight,y+h);
 for(let a=e;a;a=a.parentElement || a.getRootNode().host){
   const s=getComputedStyle(a);
   // 居中弹窗常用 translate(-50%, -50%)，边界矩形已包含平移。
   if(s.transform!=='none'){
     const m=new DOMMatrixReadOnly(s.transform);
     if(!m.is2D || m.a!==1 || m.d!==1 || m.b!==0 || m.c!==0) throw Error('transform');
   }
   if(parseFloat(s.zoom || 1)!==1 || s.rotate && s.rotate!=='none'
     || s.scale && s.scale!=='none') throw Error('transform');
   const q=a.getBoundingClientRect(), ax=q.left+a.clientLeft, ay=q.top+a.clientTop;
   // 记录实际裁剪边界的圆角；滚动条占用的空间不缩小圆角所在的边框盒。
   if(s.overflowX!=='visible' && s.overflowY!=='visible'){
     for(const [v,dy] of [['Top',1],['Bottom',-1]]){
       for(const [u,dx] of [['Left',1],['Right',-1]]){
         const radius=s['border'+v+u+'Radius'];
         if (!radius.endsWith('px') || radius.includes(' ') || !parseFloat(radius)) continue;
         const bx=parseFloat(s['border'+u+'Width']), by=parseFloat(s['border'+v+'Width']);
         const rad=Math.min(parseFloat(radius),q.width/2,q.height/2);
         if(rad>Math.max(bx,by)) corners.push([
           dx===1?q.left+bx:q.right-bx,dy===1?q.top+by:q.bottom-by,dx,dy,rad-bx,rad-by]);
       }
     }
   }
   if(a===e) continue;
   if(s.overflowX!=='visible'){ l=Math.max(l,ax);r=Math.min(r,ax+a.clientWidth) }
   if(s.overflowY!=='visible'){ t=Math.max(t,ay);d=Math.min(d,ay+a.clientHeight) }
 }
 return {x,y,w,h,l,t,r,d,corners,sx:e.scrollLeft,sy:e.scrollTop,
   gutter:root?[innerWidth-w,innerHeight-h]:[Math.max(0,e.offsetWidth-w-parseFloat(getComputedStyle(e).borderLeftWidth)
     -parseFloat(getComputedStyle(e).borderRightWidth)),
     Math.max(0,e.offsetHeight-h-parseFloat(getComputedStyle(e).borderTopWidth)
     -parseFloat(getComputedStyle(e).borderBottomWidth))],
   width:e.scrollWidth,height:e.scrollHeight,rtl:getComputedStyle(e).direction==='rtl'}
}"""


def rectangle(frame, loc, insets, *, allow_empty=False):
    """逐层与父级及 iframe 内容框相交，全程使用 CSS 像素。"""
    m = loc.evaluate(MEASURE)
    if m["rtl"]:
        raise StopRun("暂不支持 RTL 横向滚动")
    left, top, right, bottom = insets
    x, y = m["x"] + left, m["y"] + top
    w, h = m["w"] - left - right, m["h"] - top - bottom
    clip_left, t = max(x, m["l"]), max(y, m["t"])
    r, d = min(x + w, m["r"]), min(y + h, m["d"])
    corners = m.get("corners", [])
    while frame.parent_frame:
        owner = frame.frame_element()
        try:
            p = owner.evaluate(MEASURE)
        finally:
            owner.dispose()
        corners = [
            [cx + p["x"], cy + p["y"], *rest] for cx, cy, *rest in corners
        ] + p.get("corners", [])
        x, y = x + p["x"], y + p["y"]
        clip_left, t = max(p["l"], clip_left + p["x"]), max(p["t"], t + p["y"])
        r, d = min(p["r"], r + p["x"]), min(p["d"], d + p["y"])
        frame = frame.parent_frame
    # 框架原点可能落在小数 CSS 像素上。截图从首个完整像素开始，
    # 未裁剪时按 clientWidth/Height 保留整块，避免两端向内取整丢一行。
    origin_x, origin_y = math.ceil(x), math.ceil(y)
    clip = (
        math.ceil(clip_left),
        math.ceil(t),
        origin_x + w if math.isclose(r, x + w, abs_tol=1e-6) else math.floor(r),
        origin_y + h if math.isclose(d, y + h, abs_tol=1e-6) else math.floor(d),
    )
    if not allow_empty and (clip[0] >= clip[2] or clip[1] >= clip[3]):
        raise StopRun("没有可见内容")
    return {
        "size": [m["width"] - left - right, m["height"] - top - bottom],
        "window": [w, h],
        "gutter": m.get("gutter", [0, 0]),
        "clip": clip,
        "corners": [[cx - clip[0], cy - clip[1], *rest] for cx, cy, *rest in corners],
        "scroll": [m["sx"], m["sy"]],
        "bounds": [origin_x, origin_y, w, h],
        "offset": [
            round(m["sx"]) + clip[0] - origin_x,
            round(m["sy"]) + clip[1] - origin_y,
        ],
    }


def trim_repeated_edges(image, meta, insets):
    """上下边只保留首末行，左右边只保留首末列，交叉角仅出现一次。"""
    left, top, right, bottom = insets
    x, y, w, h = meta["bounds"]
    sw, sh = meta["size"]
    sx, sy = map(round, meta["scroll"])
    clip_left, t, r, b = meta["clip"]
    l2 = max(clip_left, x + left) if sx > 0 else clip_left
    t2 = max(t, y + top) if sy > 0 else t
    r2 = min(r, x + w - right) if sx + w < sw else r
    b2 = min(b, y + h - bottom) if sy + h < sh else b
    if l2 >= r2 or t2 >= b2:
        raise StopRun("固定区遮住了全部可见内容")
    dx, dy = l2 - clip_left, t2 - t
    meta["clip"] = (l2, t2, r2, b2)
    meta["offset"] = [meta["offset"][0] + dx, meta["offset"][1] + dy]
    meta["corners"] = [[cx - dx, cy - dy, *rest] for cx, cy, *rest in meta["corners"]]
    return image.crop((dx, dy, r2 - clip_left, b2 - t))
