"""只从父文档检查 iframe 宿主。无法证明隐藏或空白时仍按正常来源校验。"""

PROBE = """e => {
  if (!e.isConnected) return null;
  const b=e.getBoundingClientRect(), s=getComputedStyle(e);
  // 不按视口交集判断，滚动后才露出的框架也要采集。
  if (!e.getClientRects().length || !b.width || !b.height ||
      !e.clientWidth || !e.clientHeight ||
      s.visibility==='hidden' || s.visibility==='collapse') return 'hidden';
  for(let a=e;a;a=a.parentElement || a.getRootNode().host) {
    const style=getComputedStyle(a);
    if (style.opacity==='0' || style.contentVisibility==='hidden') return 'hidden';
  }
  if (e.hasAttribute('srcdoc') || (e.getAttribute('src') || '').trim()) return null;
  // 不能只凭无 src 判空。脚本、表单、嵌套框架及动态写入的文本都要保留。
  const d=e.contentDocument;
  if (!d || d.URL!=='about:blank' || d.readyState!=='complete' ||
      !d.body || !d.head || d.documentElement.childElementCount!==2 ||
      d.body.childElementCount || d.body.textContent.trim() || d.head.childElementCount ||
      d.body.attributes.length || d.documentElement.attributes.length ||
      d.adoptedStyleSheets?.length || d.body.shadowRoot) return null;
  return 'empty';
}"""

REASONS = {
    "hidden": "隐藏或零尺寸",
    "empty": "无 src 的空白文档",
    "ancestor": "上级框架已跳过",
}


def skip_reason(frame):
    from playwright.sync_api import Error as BrowserError

    try:
        owner = frame.frame_element()
        try:
            reason = owner.evaluate(PROBE)
        finally:
            owner.dispose()
    except BrowserError:
        return None
    if reason == "hidden":
        return reason
    if reason == "empty" and frame.url in ("", "about:blank"):
        return reason
    return None


class FrameScope:
    def __init__(self, page, previous=None):
        self.frames = tuple(page.frames)
        self.skipped = {}
        known = set(self.frames)
        checked = set(previous.active) if previous else set()

        def visit(frame):
            if frame in checked or frame is page.main_frame:
                return
            checked.add(frame)
            parent = frame.parent_frame
            if parent in known:
                visit(parent)
            reason = "ancestor" if parent in self.skipped else skip_reason(frame)
            if reason:
                self.skipped[frame] = reason

        for frame in self.frames:
            visit(frame)
        self.active = tuple(f for f in self.frames if f not in self.skipped)

    def records(self):
        return [
            {"index": i, "reason": REASONS[self.skipped[f]]}
            for i, f in enumerate(self.frames)
            if f in self.skipped
        ]
