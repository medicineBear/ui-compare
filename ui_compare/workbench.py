"""桌面任务。所有 Playwright 对象只在同一个后台线程使用。"""

import os
import sys
import time
from pathlib import Path
from queue import Empty, SimpleQueue
from threading import Event, Thread

from playwright.sync_api import Error as BrowserError
from playwright.sync_api import sync_playwright

from . import dialog
from .browser import (
    DisplayMismatch,
    StopRun,
    allowed_sources,
    collect,
    frame_label,
    frame_source,
    origin,
    site_name,
    validate_frames,
)
from .compare import compare
from .core import SIDES, new_run, save_json
from .discovery import discover
from .frame_scope import FrameScope
from .preview import confirmed_history, precheck, record_preview
from .progress import Cancelled, listening, update
from .session import ready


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


class Desk:
    def __init__(self, root):
        self.root = root
        self.context = None
        self.tabs = {}
        self.pending = None

    def open(self, pw):
        if self.context and self.context.pages:
            self.context.pages[0].bring_to_front()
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
        return self.refresh()

    def refresh(self):
        self.pending = None
        if not self.context or not self.context.pages:
            raise StopRun("请先打开专用 Edge 窗口")
        # 同步事件队列，避免读到用户刚刚关闭的标签页。
        self.context.pages[0].wait_for_timeout(20)
        self.tabs = {}
        labels = []
        for page in list(self.context.pages):
            url = page.url
            try:
                host = site_name(origin(url))
            except (StopRun, ValueError):
                continue
            try:
                title = " ".join(page.title().split())[:80]
            except BrowserError:
                # 标题暂时不可读时，仍允许用户根据来源定位。
                title = ""
            if page.is_closed() or page.url != url:
                continue
            token = str(id(page))
            self.tabs[token] = (page, url)
            labels.append(
                (token, f"{len(labels) + 1}   {title or '未命名页面'}    ·    {host}")
            )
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
            from .pairing import recompute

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
            from .orders import base, fixture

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
                        if ctx and ctx.pages:
                            try:
                                ctx.pages[0].wait_for_timeout(5)
                            except BrowserError:
                                pass
                        continue
                    if command == "quit":
                        break
                    try:
                        with listening(self.progress):
                            result = self.desk.execute(pw, command, args)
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
