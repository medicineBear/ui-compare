import os
import unittest
from types import SimpleNamespace
from unittest.mock import Mock, patch

from ui_compare.capture.session import prepare, ready, same_target

CONFIG = {
    "before": "https://old.test/orders?tab=one",
    "after": "https://new.test/#/orders",
}


def tab(url):
    page = Mock(url=url, frames=[])
    page.is_closed.return_value = False

    def navigate(url, **kwargs):
        page.url = url

    page.goto.side_effect = navigate
    return page


class LoginTests(unittest.TestCase):
    def setUp(self):
        self.pages = [tab(url) for url in CONFIG.values()]
        self.contexts = [SimpleNamespace(pages=[p]) for p in self.pages]

    def run_login(self, *answers):
        with patch("builtins.input", side_effect=answers):
            prepare(self.pages, self.contexts, CONFIG)

    def test_login_redirects_home(self):
        self.pages[0].url = "https://old.test/home"
        self.run_login("", "YES")
        self.pages[0].goto.assert_called_once_with(
            CONFIG["before"], wait_until="domcontentloaded", timeout=30000
        )
        self.pages[1].goto.assert_not_called()

    def test_popup_target_reused(self):
        original = self.pages[1]
        original.url = "https://sso.test/"
        popup = tab(CONFIG["after"])
        self.contexts[1].pages.append(popup)
        self.run_login("", "YES")
        self.assertIs(self.pages[1], popup)
        original.goto.assert_not_called()
        popup.goto.assert_not_called()

    def test_redirect_loop_requires_new_confirmation(self):
        page = self.pages[0]
        page.url = "https://sso.test/login"
        page.goto.side_effect = None
        with self.assertRaises(KeyboardInterrupt):
            self.run_login("", "q")
        page.goto.assert_called_once()
        page.screenshot.assert_not_called()

    def test_password_blocks_same_url(self):
        frame = Mock()
        frame.locator.return_value.count.return_value = 1
        self.pages[1].frames = [frame]
        self.assertFalse(ready(self.pages[1], CONFIG["after"]))
        with self.assertRaises(KeyboardInterrupt):
            self.run_login("", "q")

    def test_external_tab_never_navigated(self):
        self.contexts = []
        self.pages[1].url = "https://new.test/login"
        with self.assertRaises(KeyboardInterrupt):
            self.run_login("q")
        self.pages[1].goto.assert_not_called()

    def test_exact_route(self):
        self.assertTrue(
            same_target(
                "https://old.test:443/orders/?lang=zh&tab=one", CONFIG["before"]
            )
        )
        for url in (
            "https://old.test/login",
            "https://old.test/orders?tab=two",
            "https://sso.test/orders?tab=one",
            "https://old.test/orders?tab=one&tab=two",
        ):
            self.assertFalse(same_target(url, CONFIG["before"]))
        self.assertFalse(same_target("https://new.test/#/login", CONFIG["after"]))

    @unittest.skipUnless(os.getenv("UI_COMPARE_EDGE") == "1", "真实 Edge 登录重定向")
    def test_edge_redirect(self):
        from playwright.sync_api import sync_playwright

        config = {
            "scenario": "login-test",
            "before": "https://old.test/orders",
            "after": "https://new.test/orders",
        }
        with sync_playwright() as pw:
            browser = pw.chromium.launch(channel="msedge", headless=True)
            contexts = [browser.new_context() for _ in range(2)]
            pages = []

            def respond(route):
                req = route.request
                if req.url.endswith(
                    "/orders"
                ) and "session=demo" not in req.all_headers().get("cookie", ""):
                    route.fulfill(status=302, headers={"location": "/login"})
                elif req.url.endswith("/login"):
                    route.fulfill(
                        content_type="text/html", body='<input type="password">'
                    )
                else:
                    route.fulfill(content_type="text/html", body="<h1>Orders</h1>")

            for ctx, url in zip(contexts, (config["before"], config["after"])):
                ctx.route("**/*", respond)
                page = ctx.new_page()
                page.goto(url)
                self.assertTrue(page.url.endswith("/login"))
                ctx.add_cookies([{"name": "session", "value": "demo", "url": url}])
                pages.append(page)
            with patch("builtins.input", side_effect=["", "YES"]):
                prepare(pages, contexts, config)
            for p in pages:
                self.assertEqual(p.locator("h1").inner_text(), "Orders")
            browser.close()
