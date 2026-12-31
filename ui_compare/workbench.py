"""桌面任务。所有 Playwright 对象只在同一个后台线程使用。"""

import os
import sys
import time
from pathlib import Path
from queue import Empty, SimpleQueue
from threading import Event, Thread
from urllib.parse import urlsplit

from playwright.sync_api import Error as BrowserError
from playwright.sync_api import sync_playwright

from ui_compare.browser import collect
from ui_compare.capture import dialog
from ui_compare.capture.discovery import discover
from ui_compare.capture.frame_scope import FrameScope
from ui_compare.capture.preview import confirmed_history, precheck, record_preview
from ui_compare.capture.session import ready
from ui_compare.capture.tab_monitor import TabMonitor, target_counts
from ui_compare.capture.targets import (
    allowed_sources,
    frame_label,
    frame_source,
    origin,
    site_name,
    validate_frames,
)
from ui_compare.comparison.compare import compare
from ui_compare.core import SIDES, new_run, save_json
from ui_compare.errors import DisplayMismatch, StopRun
from ui_compare.progress import Cancelled, listening, update


def data_dir():
    if sys.platform == "win32":
        return Path(os.environ["LOCALAPPDATA"]) / "UICompare"
    return Path.home() / ".ui-compare"


def sources(pages):
    extra, inline, notices = set(), set(), []
    for side, page in zip(SIDES, pages):
        main = origin(page.url)
        scope = FrameScope(page)
        for index, frame in enumerate(scope.frames):
            if frame in scope.skipped:
                continue
            try:
                source = frame_source(frame)
            except StopRun as exc:
                raise StopRun(f"{frame_label(side, index)}，{exc}") from None
            if source is None or source == main:
                continue
            if source[0] in ("data", "blob:null"):
                inline.add(source)
                notices.append(
                    f"{frame_label(side, index)}（{source[0]} 内联文档，仅本次）"
                )
            else:
                extra.add(site_name(source))
    return sorted(extra), inline, notices


def tab_origin(url):
    """诊断仅返回固定分类，不包含地址、标题或登录参数。"""
    if not url or url.startswith(("about:blank", "about:srcdoc")):
        return None, "地址为空或空白页"
    try:
        return site_name(origin(url)), ""
    except StopRun:
        try:
            parsed = urlsplit(url)
        except ValueError:
            return None, "地址格式无效"
        if parsed.scheme in ("edge", "chrome", "edge-extension", "chrome-extension"):
            return None, "浏览器内部页或扩展页"
        if parsed.scheme in ("chrome-error", "edge-error"):
            return None, "浏览器错误页"
        if parsed.scheme not in ("http", "https"):
            return None, "非 HTTP(S) 页面"
        if parsed.username is not None or parsed.password is not None:
            return None, "地址含账号或密码"
        return None, "地址格式无效"


def pump_tabs(context, delay):
    # 由任一存活页面驱动同步事件队列。首个标签页关闭时，继续尝试其他页。
    for page in context.pages:
        if page.is_closed():
            continue
        try:
            page.wait_for_timeout(delay)
            return
        except BrowserError:
            continue
    try:
        context.wait_for_event("page", timeout=delay)
    except BrowserError:
        pass


class Desk:
    def __init__(self, root):
        self.root = root
        self.context = None
        self.monitor = None
        self.tabs = {}
        self.tab_summary = ""
        self.tab_details = ""
        self.pending = None

    def live_pages(self):
        if self.monitor:
            return self.monitor.pages()
        return list(self.context.pages)

    def open(self, pw):
        existing = self.live_pages() if self.context else []
        if existing:
            existing[0].bring_to_front()
        else:
            try:
                self.context = pw.chromium.launch_persistent_context(
                    str(self.root / "EdgeProfile"),
                    channel="msedge",
                    headless=False,
                    no_viewport=True,
                    timeout=20000,
                )
            except BrowserError:
                raise StopRun(
                    "无法启动 Edge。请检查本机 Edge、专用目录占用及公司浏览器策略。"
                ) from None
            self.context.set_default_timeout(5000)
            self.monitor = TabMonitor(self.context)
        return self.refresh()

    def refresh(self):
        self.pending = None
        if not self.context:
            raise StopRun("请先打开专用 Edge 窗口")
        titles = {}
        deadline = time.monotonic() + 2
        # 至少同步两轮。地址变化、空白过渡页或不足两页时延长等待。
        previous = None
        for attempt, delay in enumerate((40, 180, 350, 550), 1):
            pump_tabs(self.context, delay)
            for page in self.live_pages():
                key = (page, page.url)
                if key in titles or page.is_closed() or not tab_origin(page.url)[0]:
                    continue
                if time.monotonic() >= deadline:
                    break
                try:
                    title = page.locator(":root").first.evaluate(
                        "e => e.ownerDocument.title", timeout=350
                    )
                    if isinstance(title, str) and page.url == key[1]:
                        titles[key] = " ".join(title.split())[:80]
                except BrowserError:
                    # 页面繁忙时标题可暂缺，不影响选择。
                    pass
            current = tuple(
                (page, page.url) for page in self.live_pages() if not page.is_closed()
            )
            transient = any(
                not url or url.startswith("about:blank") for _, url in current
            )
            if (
                current == previous
                and not transient
                and sum(bool(tab_origin(url)[0]) for _, url in current) >= 2
            ):
                break
            previous = current

        # 标题读取会推进浏览器事件。最终按最新地址整体建立列表，避免漏掉跳转中的标签。
        pages = self.live_pages()
        cdp = None
        if self.monitor:
            cdp = target_counts(self.context, pages, tab_origin)
            pages = self.live_pages()
            if cdp and cdp[1] > sum(bool(tab_origin(p.url)[0]) for p in pages):
                # Edge 已发现新网页时留出 Playwright 派发 page 事件的时间。
                for delay in (250, 500):
                    pump_tabs(self.context, delay)
                    pages = self.live_pages()
                    if sum(bool(tab_origin(p.url)[0]) for p in pages) >= cdp[1]:
                        break
                cdp = target_counts(self.context, pages, tab_origin)
                pages = self.live_pages()
            self.monitor.changed = False
        tabs, labels, details = {}, [], []
        for index, page in enumerate(pages, 1):
            url = page.url
            host, reason = tab_origin(url)
            if page.is_closed():
                reason = "已关闭"
            elif host:
                token = str(id(page))
                tabs[token] = (page, url)
                row = len(labels) + 1
                title = titles.get((page, url), "")
                labels.append(
                    (token, f"{row}   {title or '未命名页面'}    ·    {host}")
                )
                reason = f"可选 · 列表第 {row} 行" + ("" if title else "（无标题）")
            details.append(f"标签 {index}　{reason}")
        self.tabs = tabs
        self.tab_summary = (
            f"专用 Edge 返回 {len(pages)} 个标签页，可选 {len(labels)} 个"
        )
        checks = []
        if self.monitor:
            checks.append(self.monitor.counts(pages))
            if cdp is None:
                checks.append("CDP 核对不可用，已使用专用窗口的列表和事件记录。")
            else:
                self.tab_summary += f" · CDP 可选网页 {cdp[1]} 个"
                checks.append(
                    f"CDP 同一会话共 {cdp[0]} 个页面，其中 HTTP(S) 可选网页 {cdp[1]} 个。"
                )
                if cdp[1] > len(labels):
                    checks.append(
                        "Edge 仍有网页未绑定。请切换到缺失的标签页，使其恢复活动，再刷新列表。"
                    )
        self.tab_details = "\n".join(
            [
                self.tab_summary + f"（扫描 {attempt} 轮）",
                *checks,
                *details,
                "",
                "序号按工具收到的顺序排列，可能与标签栏顺序不同。",
                "支持在专用 Edge 中按 Ctrl+T 新建标签页。诊断不会重载页面。",
            ]
        )
        if not pages:
            raise StopRun("专用 Edge 未返回任何标签页，请点击「打开 Edge」重新连接。")
        return labels

    def selected(self, key):
        if key not in self.tabs:
            raise StopRun("请刷新并选择标签页")
        page, url = self.tabs[key]
        if not page.is_closed():
            page.wait_for_timeout(0)
        if page.is_closed() or page.url != url:
            raise StopRun("标签页已关闭或地址已改变，请刷新后重新选择")
        return page

    def prepare(self, left, right, scope):
        self.pending = None
        if left == right:
            raise StopRun("请选择两个不同的标签页")
        pages = [self.selected(k) for k in (left, right)]
        extras, inline, notices = sources(pages)
        config = {
            "scenario": "桌面页面对比",
            "scope": scope,
            "allow": extras,
            "_inline": inline,
            "_confirmed": True,
            **{s: p.url for s, p in zip(SIDES, pages)},
        }
        if scope == "manual":
            config = dialog.bind_manual(pages, config)
            for key in (left, right):
                self.selected(key)
            extras, inline, notices = sources(pages)
            config.update(allow=extras, _inline=inline)
        else:
            config = dialog.bind(pages, config)
        self.pending = (left, right, config)
        return config["scope"], extras + notices

    def preview(self, ignore_time, value_masks, repick=None):
        if not self.pending or not self.pending[2].get("_selection"):
            raise StopRun("请重新点选两侧弹窗")
        left, right, config = self.pending
        pages = [self.selected(k) for k in (left, right)]
        config = {**config, "ignoreTime": ignore_time, "valueMasks": value_masks}
        cancelled = False
        if repick is not None:
            if repick not in SIDES:
                raise StopRun("无效的重选方向")
            try:
                config = dialog.bind_manual(pages, config, repick)
            except Cancelled:
                # Esc 仅放弃本次重选。桌面工具的取消仍由 update 中断任务。
                update()
                cancelled = True
        result = precheck(pages, config)
        checks = config.setdefault("_prechecks", [])
        checks.append(record_preview(result, repick, cancelled))
        note = "已取消重选，保留原选区。" if cancelled else ""
        self.pending = (left, right, config)
        return {**result, "note": note, "selection": config["_selection"]}

    def capture(self, destination=None, ignore_time="off", value_masks=None):
        if not self.pending:
            raise StopRun("请重新选择并确认页面")
        left, right, config = self.pending
        config["ignoreTime"] = ignore_time
        if value_masks:
            config["valueMasks"] = value_masks
        self.pending = None
        history = (
            confirmed_history(config.pop("_prechecks"))
            if config.get("_prechecks")
            else None
        )
        start = time.monotonic()
        update("检查页面和框架", 2)
        pages = [self.selected(k) for k in (left, right)]
        for side, page in zip(SIDES, pages):
            validate_frames(page, allowed_sources(config, side), side)
        for side, page in zip(SIDES, pages):
            if not ready(page, config[side]):
                raise StopRun("请完成登录并确认页面没有可见的密码框")
            dialog.check(page, config, side)
        parent = self.root / "Reports" if destination is None else destination.parent
        try:
            if parent != self.root / "Reports" and not parent.is_dir():
                raise StopRun("保存位置已不可用，请重新选择目录。")
            output = new_run(
                parent, destination.name if destination is not None else ""
            )
        except FileExistsError:
            raise StopRun(
                "同名文件或目录已存在，请更换目录名。已有报告未被覆盖。"
            ) from None
        except OSError:
            raise StopRun("无法创建报告目录，请检查目录名长度及写入权限。") from None
        if history:
            save_json(output / "precheck.json", history)
        try:
            config = discover(pages, config, output)
            update(
                f"匹配 {len(config['regions'])} 对 · 待确认 {len(config['pending'])} 项",
                18,
            )
            collect(pages, config, output)
        except DisplayMismatch as exc:
            save_json(
                output / "failure.json",
                {"reason": "display_mismatch", "message": str(exc)},
            )
            raise
        result = compare(output, started=start)
        return (
            output / "report.html",
            result["status"]
            if result["status"] == "partial"
            else result["comparisonStatus"],
            result["verdict"],
            len(config["regions"]),
        )

    def execute(self, pw, command, args):
        if command == "pair":
            from ui_compare.comparison.pairing import recompute

            source, destination, pairs = args
            try:
                result = recompute(source, destination, pairs)
            except FileExistsError:
                raise StopRun("报告目录已存在，请更换目录名。") from None
            except (OSError, ValueError, KeyError, TypeError):
                raise StopRun(
                    "离线重算失败，请检查原报告分块、配对关系和保存目录。"
                ) from None
            status = (
                "partial"
                if result["status"] == "partial"
                else result["comparisonStatus"]
            )
            return destination / "report.html", status, result["verdict"], len(pairs)
        if command == "open":
            return self.open(pw)
        if command == "demo":
            from ui_compare.demos.orders import base, fixture

            self.open(pw)
            keys = []
            for side in SIDES:
                page = self.context.new_page()
                # 只在新建的两个演示标签内拦截请求，其他标签不受影响。
                fixture(page, dialog=True)
                page.goto(base(side), wait_until="load", timeout=30000)
                keys.append(str(id(page)))
            return self.refresh(), keys
        if command == "refresh":
            return self.refresh()
        if command == "new_tab":
            if not self.context:
                raise StopRun("请先打开专用 Edge 窗口")
            page = self.context.new_page()
            page.bring_to_front()
            return
        if command == "tab_check":
            items = self.refresh()
            return items, self.tab_details
        if command == "focus":
            self.selected(*args).bring_to_front()
        elif command == "diagnose":
            return dialog.diagnose([self.selected(k) for k in args])
        elif command == "prepare":
            scope, extras = self.prepare(*args)
            return scope, extras, self.pending[2].get("_selection", [])
        elif command == "preview":
            return self.preview(*args)
        elif command == "capture":
            return self.capture(*args)
        else:
            raise StopRun("未知操作")


class Worker(Thread):
    def __init__(self, root):
        super().__init__(daemon=True)
        self.root = root
        self.desk = Desk(root)
        self.requests = SimpleQueue()
        self.events = SimpleQueue()
        self.cancel = Event()

    def submit(self, command, *args):
        self.cancel.clear()
        self.requests.put((command, args))

    def progress(self, message, percent):
        if self.cancel.is_set():
            raise Cancelled("任务已取消。已写入的分块保留在本地任务目录。")
        if message:
            self.events.put(("progress", (message, percent)))

    def run(self):
        try:
            with sync_playwright() as pw:
                while True:
                    try:
                        command, args = self.requests.get(timeout=0.25)
                    except Empty:
                        # 持续处理新标签页和关闭事件，不跨线程访问 Playwright。
                        ctx = self.desk.context
                        if ctx:
                            try:
                                if ctx.pages:
                                    pump_tabs(ctx, 5)
                                monitor = self.desk.monitor
                                if (
                                    monitor
                                    and monitor.changed
                                    and not self.desk.pending
                                ):
                                    monitor.changed = False
                                    self.events.put(
                                        (
                                            "tab_summary",
                                            "检测到标签页变化，点击「刷新标签页」更新列表。",
                                        )
                                    )
                            except BrowserError:
                                pass
                        continue
                    if command == "quit":
                        break
                    try:
                        with listening(self.progress):
                            result = self.desk.execute(pw, command, args)
                        if command in ("refresh", "open", "demo", "tab_check"):
                            self.events.put(("tab_summary", self.desk.tab_summary))
                        self.events.put((command, result))
                        del result
                    except dialog.DialogMismatch as exc:
                        try:
                            details = self.desk.execute(pw, "diagnose", args[:2])
                        except (StopRun, BrowserError):
                            details = "页面已变化，请刷新标签页后重新诊断。"
                        self.events.put(
                            ("dialog_mismatch", str(exc) + "\n\n" + details)
                        )
                    except DisplayMismatch as exc:
                        self.events.put(("mismatch", str(exc)))
                    except StopRun as exc:
                        self.events.put(("error", str(exc)))
                    except BrowserError:
                        self.events.put(
                            (
                                "error",
                                "Edge 连接中断或画面无法读取，请重新打开或刷新标签页。",
                            )
                        )
                    except Exception as exc:  # noqa: BLE001 - 不向桌面传递业务页面原文
                        self.events.put(
                            (
                                "error",
                                f"操作失败（{type(exc).__name__}），请检查磁盘空间、目录权限和页面状态。",
                            )
                        )
                if self.desk.context:
                    self.desk.context.close()
        except Exception:  # noqa: BLE001 - 驱动启动或退出失败
            self.events.put(("fatal", "浏览器驱动不可用，请检查安装包是否完整并重启。"))
