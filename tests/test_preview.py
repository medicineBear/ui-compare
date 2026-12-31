"""使用实际截图裁剪、遮挡和发现代码，模拟 Edge 标签页和人工点选。"""

import json
from io import BytesIO
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import Mock, patch

from PIL import Image

from tests.test_browser import mock_page
from ui_compare import browser
from ui_compare.capture import dialog
from ui_compare.capture.preview import confirmed_history, warnings_for
from ui_compare.comparison.compare import compare, replay
from ui_compare.comparison.report import precheck_html
from ui_compare.core import new_run
from ui_compare.progress import Cancelled
from ui_compare.workbench import Desk


def item(size, frames, regions):
    return {
        "size": size,
        "frames": frames,
        "regions": regions,
        "clipped": False,
        "incomplete": False,
    }


def root(width):
    node = Mock()
    node.evaluate.side_effect = lambda js: (
        {
            "x": 2,
            "y": 3,
            "w": width,
            "h": 20,
            "width": width,
            "height": 20,
            "l": 2,
            "t": 3,
            "r": 2 + width,
            "d": 23,
            "sx": 0,
            "sy": 0,
            "rtl": False,
        }
        if js == browser.MEASURE
        else {"frames": [], "regions": []}
    )
    return node


class PreviewTests(TestCase):
    def test_warnings(self):
        a = item([1228, 694], 6, 10)
        b = item([520, 404], 4, 2)
        self.assertEqual(len(warnings_for([a, b])), 3)
        self.assertFalse(warnings_for([item([520, 404], 3, 2), b]))
        self.assertTrue(warnings_for([item([520, 404], 4, 0), b]))
        self.assertTrue(warnings_for([item([520, 404], 0, 2), item([520, 404], 1, 2)]))
        self.assertTrue(warnings_for([item([780, 404], 4, 2), b]))
        self.assertTrue(warnings_for([{**b, "clipped": True}, b]))
        self.assertTrue(warnings_for([{**b, "incomplete": True}, b]))

    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.desk = Desk(Path(tmp.name))
        self.pages = [mock_page(f"https://{s}.test/") for s in ("old", "new")]
        buf = BytesIO()
        image = Image.new("RGB", (40, 30), "white")
        image.putpixel((2, 3), (255, 0, 251))
        image.save(buf, "PNG")
        for page in self.pages:
            page.title.return_value = "订单"
            page.main_frame.locator.return_value.count.return_value = 0
            page.screenshot.return_value = buf.getvalue()
            prop = Mock()
            prop.json_value.return_value = {
                "tag": "div",
                "label": "订单",
                "width": 30,
                "height": 20,
            }
            page.evaluate_handle.return_value.get_properties.return_value = {
                "details": prop
            }
        self.desk.context = Mock(pages=self.pages)
        keys = [k for k, _ in self.desk.refresh()]
        self.nodes = [root(30), root(15)]
        with patch.object(dialog, "pick", side_effect=self.nodes):
            self.desk.prepare(*keys, "manual")

    def preview(self, side=None):
        return self.desk.execute(
            None, "preview", ("time", {"dates": True, "rules": ["SO-{数字}"]}, side)
        )

    def test_preview_and_repick(self):
        for page in self.pages:
            page.screenshot.assert_not_called()
        data = self.preview()
        self.assertTrue(data["warnings"])
        with Image.open(BytesIO(data["items"][0]["image"])) as im:
            self.assertEqual(im.size, (30, 20))
            self.assertEqual(im.getpixel((0, 0)), (210, 216, 224))
        self.assertTrue(self.pages[0].screenshot.call_args.kwargs["style"])
        for i, side in enumerate(("before", "after")):
            other = ("after", "before")[i]
            retained = self.desk.pending[2]["_dialogs"][other]
            replacement = root(15)
            with patch.object(dialog, "pick", return_value=replacement) as pick:
                result = self.preview(side)
                pick.assert_called_once_with(self.pages[i], dialog.TITLES[i])
            self.assertFalse(any("尺寸差异较大" in w for w in result["warnings"]))
            self.assertTrue(any("选区过小" in w for w in result["warnings"]))
            self.assertIs(self.desk.pending[2]["_dialogs"][other], retained)
            self.assertIs(self.desk.pending[2]["_dialogs"][side], replacement)
        self.assertFalse(list(self.desk.root.iterdir()))

    def test_cancel_and_changed_selection(self):
        with patch.object(dialog, "pick", side_effect=Cancelled("取消")):
            self.assertIn("保留原选区", self.preview("after")["note"])
        self.assertIs(self.desk.pending[2]["_dialogs"]["after"], self.nodes[1])
        self.pages[0].evaluate.return_value = False
        with self.assertRaisesRegex(browser.StopRun, "旧版弹窗状态"):
            self.preview()

    def test_unapproved_frame(self):
        self.pages[0].frames.append(Mock(url="https://unapproved.test/x"))
        with self.assertRaisesRegex(browser.StopRun, "未获准"):
            self.preview()
        self.pages[0].screenshot.assert_not_called()

    def test_cell_warnings(self):
        old = {**item([107, 30], 0, 0), "tag": "td"}
        new = {**item([107, 29], 0, 0), "tag": "th"}
        warnings = warnings_for([old, new])
        self.assertEqual(len(warnings), 3)
        for text in [
            "选区过小",
            "元素类型不一致",
            "旧版 td",
            "新版 th",
            "两侧均未发现",
        ]:
            self.assertIn(text, "".join(warnings))
        normal = {**item([50, 50], 0, 1), "tag": "div"}
        self.assertEqual(warnings_for([normal, normal]), [])
        self.assertEqual(len(warnings_for([normal, {**normal, "size": [49, 50]}])), 1)
        self.assertEqual(len(warnings_for([normal, {**normal, "tag": "section"}])), 1)
        self.assertEqual(len(warnings_for([item([500, 400], 0, 0)] * 2)), 1)

    def test_history_and_manual_override(self):
        self.preview()
        with patch.object(dialog, "pick", return_value=root(20)):
            self.preview("before")
        with patch.object(dialog, "pick", side_effect=Cancelled("取消")):
            self.preview("after")
        with patch.object(dialog, "pick", return_value=root(20)):
            self.preview("after")
        self.assertFalse(list(self.desk.root.iterdir()))
        file, *_ = self.desk.capture(
            ignore_time="time", value_masks={"dates": True, "rules": ["SO-{数字}"]}
        )
        path = file.parent
        raw = (path / "precheck.json").read_text(encoding="utf-8")
        for private in ["订单", "SO-", "https://", "image", "selector"]:
            self.assertNotIn(private, raw)
        history = json.loads(raw)
        self.assertEqual(history["decision"], "continueWithWarnings")
        self.assertEqual(history["repickCount"], 2)
        checks = history["checks"]
        self.assertEqual(
            [c["action"] for c in checks],
            ["initial", "repick", "cancelRepick", "repick"],
        )
        self.assertEqual(
            [c["side"] for c in checks], [None, "before", "after", "after"]
        )
        self.assertEqual(
            [
                [c["selections"][s]["revision"] for s in ("before", "after")]
                for c in checks
            ],
            [[1, 1], [2, 1], [2, 1], [2, 2]],
        )
        self.assertEqual(
            checks[0]["selections"]["after"], checks[1]["selections"]["after"]
        )
        self.assertEqual(checks[1]["selections"], checks[2]["selections"])
        self.assertEqual(checks[-1]["selections"]["after"]["bounds"], [2, 3, 20, 20])
        self.assertEqual(
            json.loads((path / "manifest.json").read_text(encoding="utf-8"))[
                "precheck"
            ],
            history,
        )
        html = file.read_text(encoding="utf-8")
        for text in [
            "初始选区",
            "重选旧版",
            "取消重选新版",
            "人工确认继续对比",
            "选区过小",
        ]:
            self.assertIn(text, html)
        output = new_run(self.desk.root)
        replay(path, output)
        self.assertEqual(compare(output)["precheck"], history)

    def test_cleared_warning_and_html_escaping(self):
        self.preview()
        checks = self.desk.pending[2]["_prechecks"]
        checks[0]["warnings"] = ["<script>test</script>"]
        history = confirmed_history(
            [
                *checks,
                {**checks[0], "warnings": [], "action": "repick", "side": "after"},
            ]
        )
        self.assertEqual(history["decision"], "confirm")
        html = precheck_html(history)
        self.assertIn("人工确认采集", html)
        self.assertIn("无提醒", html)
        self.assertNotIn("<script>", html)
        self.assertNotIn("人工确认继续对比", html)
