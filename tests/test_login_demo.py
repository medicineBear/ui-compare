import json
import os
import tempfile
import unittest
from unittest.mock import Mock

from ui_compare.browser import StopRun, run_edge
from ui_compare.core import SIDES, new_run
from ui_compare.demos.login_demo import base, config, fixture, simulate


class DemoTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = new_run(temp.name)

    def test_routes(self):
        for side in SIDES:
            ctx = Mock()
            log = fixture(ctx, side)
            respond = ctx.route.call_args.args[1]

            def request(url, cookie="", respond=respond):
                route = Mock()
                route.request.url = url
                route.request.all_headers.return_value = {"cookie": cookie}
                respond(route)
                if route.abort.called:
                    return None
                return route.fulfill.call_args.kwargs["body"]

            root = base(side)
            self.assertIsNone(request("https://external.invalid/"))
            child = f"https://{side}.warehouse.test/east/1"
            self.assertIsNone(request(child))
            login = request(root)
            self.assertNotIn("<input", login)
            self.assertIn("模拟登录", login)
            cookie = "orders_demo=yes"
            if side == "before":
                self.assertIn("location.replace('/home')", login)
                self.assertIn("首页", request(root + "home", cookie))
            else:
                self.assertIn("location.replace('/')", login)
            self.assertIn("订单处理中心", request(root, cookie))
            self.assertIn("iframe", request(child))
            self.assertEqual(
                log,
                ["login", "home", "orders"]
                if side == "before"
                else ["login", "orders"],
            )

    def test_resume_only_before(self):
        tabs, contexts, steps = [], [], {}
        for side in SIDES:
            p = Mock(url=base(side) + "login", frames=[])
            p.is_closed.return_value = False
            p.locator.return_value.inner_text.return_value = "订单处理中心"
            steps[side] = ["login"]

            def click(p=p, side=side):
                p.url = base(side) + ("home" if side == "before" else "")
                steps[side].append("home" if side == "before" else "orders")

            p.get_by_role.return_value.click.side_effect = click

            def navigate(url, p=p, side=side, **kw):
                p.url = url
                steps[side].append("orders")

            p.goto.side_effect = navigate
            tabs.append(p)
            contexts.append(Mock(pages=[p]))
        simulate(tabs, contexts, steps, self.path)
        self.assertTrue(json.loads((self.path / "login.json").read_text())["passed"])
        tabs[0].goto.assert_called_once()
        tabs[1].goto.assert_not_called()

    def test_no_external_auto_login(self):
        with self.assertRaises(StopRun):
            run_edge(
                self.path,
                {**config(), "before": "https://external.invalid/"},
                demo=True,
                complex_demo=True,
                login_demo=True,
            )

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "真实 Edge 内置登录演示")
    def test_live_flow(self):
        score = run_edge(
            self.path,
            config(),
            demo=True,
            complex_demo=True,
            login_demo=True,
            discover_only=True,
            headless=True,
        )
        self.assertTrue(score["passed"])
        self.assertTrue(json.loads((self.path / "login.json").read_text())["passed"])
