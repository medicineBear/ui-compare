"""使用实际截图裁剪、遮挡和发现代码，模拟 Edge 标签页和人工点选。"""

from io import BytesIO
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest import TestCase
from unittest.mock import Mock, patch

from PIL import Image

from tests.test_browser import mock_page
from ui_compare import browser, dialog
from ui_compare.preview import warnings_for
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
            self.assertFalse(result["warnings"])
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
