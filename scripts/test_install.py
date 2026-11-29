import http.server
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import unittest

ROOT = Path(__file__).resolve().parent.parent


class ConsoleIntegrationTests(unittest.TestCase):
    def fixture(self, path):
        for name in ("src/components", "src/locales"):
            (path / name).mkdir(parents=True, exist_ok=True)
        (path / "src/App.tsx").write_text("const QualityTest = lazy(() => import('./pages/QualityTest'))\n<Route path=\"/quality-test\" element={<QualityTest />} />\n")
        (path / "src/components/Layout.tsx").write_text("  { to: '/quality-test', labelKey: 'nav.qualityTest', icon: <FlaskConical className=\"size-[18px]\" /> },\n")
        for language in ("zh", "zh-TW", "en"):
            (path / f"src/locales/{language}.json").write_text('{"nav":{"qualityTest":"existing"}}')

    def run_script(self, path):
        return subprocess.run([sys.executable, str(ROOT / "scripts/integrate_console.py"), "--frontend", str(path)], capture_output=True)

    def test_idempotent_route_and_menu_with_existing_labels_preserved(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            self.fixture(path)
            self.assertEqual(self.run_script(path).returncode, 0)
            before = {p.relative_to(path).as_posix(): p.read_bytes() for p in path.rglob("*") if p.is_file()}
            self.assertEqual(self.run_script(path).returncode, 0)
            self.assertEqual(before, {p.relative_to(path).as_posix(): p.read_bytes() for p in path.rglob("*") if p.is_file()})
            self.assertEqual((path / "src/App.tsx").read_text().count('path="/model-attribution"'), 1)
            self.assertEqual(json.loads((path / "src/locales/zh.json").read_text(encoding="utf-8"))["nav"]["qualityTest"], "existing")

    def test_unknown_layout_is_rejected_before_source_changes(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory)
            self.fixture(path)
            (path / "src/components/Layout.tsx").write_text("custom layout")
            before = {p.relative_to(path).as_posix(): p.read_bytes() for p in path.rglob("*") if p.is_file()}
            self.assertNotEqual(self.run_script(path).returncode, 0)
            self.assertEqual(before, {p.relative_to(path).as_posix(): p.read_bytes() for p in path.rglob("*") if p.is_file()})


class BootstrapTests(unittest.TestCase):
    def test_pin_enforcement_is_required_and_credentials_are_not_printed(self):
        for strict in (True, False):
            with self.subTest(strict=strict), tempfile.TemporaryDirectory() as directory:
                class Backend(http.server.BaseHTTPRequestHandler):
                    def log_message(self, *args):
                        pass

                    def reply(self, status, value):
                        raw = json.dumps(value).encode()
                        self.send_response(status)
                        self.send_header("Content-Type", "application/json")
                        self.send_header("Content-Length", str(len(raw)))
                        self.end_headers()
                        self.wfile.write(raw)

                    def do_GET(self):
                        if self.headers.get("Authorization") != "Bearer test-admin-key":
                            self.reply(401, {})
                            return
                        self.reply(200, {"keys": []})

                    def do_POST(self):
                        data = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
                        if self.path == "/api/admin/keys":
                            if not data.get("limits", {}).get("external_scheduler"):
                                self.reply(400, {})
                                return
                            self.reply(200, {"id": 8, "key": "test-execution-key"})
                        elif self.path == "/v1/responses":
                            self.reply(400 if strict else 200, {"error": {"code": "pinned_account_required"}} if strict else {})
                        else:
                            self.reply(404, {})

                server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Backend)
                worker = threading.Thread(target=server.serve_forever, daemon=True)
                worker.start()
                try:
                    output = Path(directory) / "service.env"
                    env = os.environ.copy()
                    env["CODEX_ADMIN_KEY"] = "test-admin-key"
                    result = subprocess.run([sys.executable, str(ROOT / "scripts/bootstrap_key.py"), "--upstream", f"http://127.0.0.1:{server.server_port}", "--output", str(output)], env=env, capture_output=True)
                    self.assertEqual(result.returncode == 0, strict)
                    self.assertEqual(output.exists(), strict)
                    self.assertNotIn(b"test-admin-key", result.stdout + result.stderr)
                    self.assertNotIn(b"test-execution-key", result.stdout + result.stderr)
                    if strict:
                        self.assertIn("CODEX_DETECTOR_KEY_ID=8", output.read_text())
                finally:
                    server.shutdown()
                    server.server_close()
                    worker.join()


if __name__ == "__main__":
    unittest.main()
