"""python -m ui_compare"""

import argparse
import subprocess
import sys
import time
from importlib.util import find_spec
from pathlib import Path

from PIL import Image

from ui_compare.browser import StopRun, read_config, run_edge
from ui_compare.comparison.compare import compare, replay
from ui_compare.comparison.report import render
from ui_compare.core import SIDES, new_run, region, save_json, snapshot, tile
from ui_compare.demos.demo import synthetic


def parser():
    cli = argparse.ArgumentParser(description="Edge UI 升级差异比较 PoC")
    sub = cli.add_subparsers(dest="cmd", required=True)
    sub.add_parser("demo", help="离线模拟 V0.2 的固定表头案例").add_argument(
        "--missing", action="store_true"
    )
    demo = sub.add_parser("browser-demo", help="使用本机 Edge 对照嵌套测试页")
    demo.add_argument("--headless", action="store_true")
    demo.add_argument(
        "--auto", action="store_true", help="忽略预设区域，自动发现后采集"
    )
    complex_cmd = sub.add_parser("complex-demo", help="订单工作台配对验收")
    complex_cmd.add_argument("--headless", action="store_true")
    complex_cmd.add_argument(
        "--login", action="store_true", help="先验证本地模拟登录及目标页恢复"
    )
    complex_cmd.add_argument(
        "--dialog", action="store_true", help="验证同一 URL 下的订单详情弹窗"
    )
    complex_cmd.add_argument(
        "--ignore-time",
        choices=("off", "seconds", "time"),
        default="off",
        help="演示时间值过滤",
    )
    mode = complex_cmd.add_mutually_exclusive_group()
    mode.add_argument(
        "--preview", action="store_true", help="只输出可离线查看的双版本页面"
    )
    mode.add_argument("--match-only", action="store_true", help="只验收配对，不截图")
    discover = sub.add_parser("discover", help="只发现区域并生成配置，不截图")
    source = discover.add_mutually_exclusive_group(required=True)
    source.add_argument("--demo", action="store_true")
    source.add_argument("--config", type=Path)
    discover.add_argument("--cdp-port", type=int)
    capture = sub.add_parser("capture", help="按配置采集两个获批的测试页面")
    capture.add_argument("config", type=Path)
    capture.add_argument(
        "--auto", action="store_true", help="重新发现并替代配置中的区域"
    )
    capture.add_argument("--cdp-port", type=int)
    sub.add_parser("replay", help="读取已保存的快照并重算").add_argument(
        "source", type=Path
    )
    pair = sub.add_parser("images", help="比较两张已脱敏 PNG 图片")
    pair.add_argument("images", nargs=2, type=Path)
    for command in sub.choices.values():
        command.add_argument("--output", default="output", type=Path)
        command.add_argument("--threshold", type=int, default=12)
    desktop = sub.add_parser("desktop", help="启动桌面对比工具")
    desktop.add_argument("--self-test", action="store_true", help="执行桌面自检后退出")
    return cli


def launch_desktop(self_test):
    options = ["--self-test"] if self_test else []
    if find_spec("PySide6") is not None:
        from ui_compare.desktop import main as desktop_main

        return desktop_main(options)

    # 桌面依赖单独加载，保留 CLI 的轻量环境和项目的 Nexus 配置。
    command = [
        "uv",
        "run",
        "--locked",
        "--with-requirements",
        "requirements-desktop.txt",
        "python",
        "-m",
        "ui_compare.desktop",
        *options,
    ]
    try:
        return subprocess.call(command, cwd=Path(__file__).resolve().parents[1])
    except FileNotFoundError:
        print("未找到 uv，请安装 uv 或在当前环境安装桌面依赖。", file=sys.stderr)
        return 1


def main(argv=None):
    args = parser().parse_args(argv)
    if args.cmd == "desktop":
        return launch_desktop(args.self_test)
    path = new_run(args.output)
    started = time.monotonic()
    print("任务目录", path.resolve(), flush=True)
    try:
        if not 0 <= args.threshold <= 255:
            raise StopRun("阈值应在 0 至 255 之间")
        if args.cmd == "demo":
            synthetic(path, args.missing)
        elif args.cmd == "replay":
            replay(args.source, path)
        elif args.cmd == "images":
            for side, image in zip(SIDES, args.images):
                snap = snapshot("手动导入，仅限已脱敏图片", side)
                with Image.open(image, formats=["PNG"]) as im:
                    entry = region(im.size)
                    tile(path / side, entry, im.convert("RGB"), 0, 0)
                snap["regions"]["导入图片"] = entry
                save_json(path / side / "snapshot.json", snap)
        elif args.cmd == "discover":
            if args.demo and args.cdp_port is not None:
                raise StopRun("演示模式不使用 CDP")
            config = read_config(
                args.config
                or Path(__file__).resolve().parents[1] / "examples/demo.json"
            )
            generated = run_edge(
                path, config, demo=args.demo, cdp_port=args.cdp_port, discover_only=True
            )
            return 2 if generated["pending"] or generated["discoveryIssues"] else 0
        elif args.cmd == "complex-demo":
            from ui_compare.demos.orders import base, pages
            from ui_compare.demos.orders import config as orders_config

            if args.preview and args.login:
                raise StopRun("模拟登录需要启动 Edge，请去掉 --preview")
            if args.preview:
                for side in SIDES:
                    page = path / f"{side}.html"
                    page.write_text(
                        pages(side, inline=True, dialog=args.dialog)[base(side)],
                        encoding="utf-8",
                    )
                    print(page.resolve())
                return 0
            score = run_edge(
                path,
                {**orders_config(), "ignoreTime": args.ignore_time},
                demo=True,
                complex_demo=True,
                login_demo=args.login,
                dialog_demo=args.dialog,
                discover_only=args.match_only,
                headless=args.headless,
            )
            if not score["passed"]:
                return 1
            if args.match_only:
                return 0
        elif args.cmd == "browser-demo":
            config = read_config(
                Path(__file__).resolve().parents[1] / "examples/demo.json"
            )
            run_edge(path, config, demo=True, headless=args.headless, auto=args.auto)
        else:
            run_edge(
                path, read_config(args.config), cdp_port=args.cdp_port, auto=args.auto
            )
        result = compare(path, args.threshold, started)
        print(result["status"], result["verdict"], path.resolve() / "report.html")
        if args.cmd == "complex-demo":
            expected = (
                {"added": 1, "removed": 1, "ambiguous": 4}
                if not args.dialog
                else {"added": 0, "removed": 0, "ambiguous": 0}
            )
            clean = (
                result["status"] == "complete" and result["singleCounts"] == expected
            )
            east = next(p["key"] for p in score["correct"] if p["before"] == "east")
            table = next((r for r in result["regions"] if r["key"] == east), None)
            if (
                clean
                and table
                and table["changed"]
                and all(
                    info.get("insets") == [108, 30, 0, 0]
                    and info["fixedCoverage"]["coverage"] == 1
                    for info in table["sides"].values()
                )
            ):
                print(
                    "弹窗验收通过，已检出华东仓变化"
                    if args.dialog
                    else "预设待确认项符合预期，已检出华东仓变化"
                )
                return 0
            print("请核对采集异常、华东仓固定行列覆盖率和第 7 行变化")
            return 2
        return (
            0
            if result["comparisonStatus"] == "complete"
            and result["status"] == "complete"
            else 2
        )
    except (Exception, KeyboardInterrupt) as exc:  # noqa: BLE001 - CLI 输出禁止包含页面原文
        cancelled = isinstance(exc, KeyboardInterrupt)
        if cancelled:
            message = "操作者取消"
        elif isinstance(exc, StopRun):
            message = str(exc)
        elif isinstance(exc, ImportError):
            message = "缺少运行依赖，请检查 uv sync"
        else:
            # Playwright 的异常可能带原始 URL、选择器、DOM 和请求参数。
            message = f"{type(exc).__name__}，请检查配置、快照路径、Edge 和访问策略"
        failure = {
            "status": "cancelled" if cancelled else "failed",
            "scenario": args.cmd,
            "verdict": "unknown",
            "regions": [],
            "errors": [message],
            "run": path.name,
        }
        for side in SIDES:
            if (path / side / "errors.json").exists():
                failure["errors"].append(f"{side} 恢复或采集异常，详见该侧 errors.json")
        save_json(path / "manifest.json", failure)
        render(path, failure)
        print(message, file=sys.stderr)
        return 130 if cancelled else 1


if __name__ == "__main__":
    sys.exit(main())
