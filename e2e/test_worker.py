from __future__ import annotations

import os
import shutil
import subprocess
import urllib.request
from pathlib import Path

from common import REPO_ROOT, SkipTest, TestRunner, run_cmd, stop_process, wait_until

WORKER_DIR = REPO_ROOT / "worker"
WORKER_TEST_FILE = WORKER_DIR / "test" / "worker.test.mjs"
WORKER_PORT = 18787
WORKER_URL = f"http://127.0.0.1:{WORKER_PORT}"


def run_suite(runner: TestRunner) -> None:
    suite = "worker"
    if not shutil.which("node") or not shutil.which("npm"):
        runner.run(suite, "worker_node_available", lambda: (_ for _ in ()).throw(SkipTest("node/npm not in PATH")))
        return

    npm_cmd = "npm.cmd" if os.name == "nt" else "npm"
    npx_cmd = "npx.cmd" if os.name == "nt" else "npx"

    def test_typecheck() -> str:
        run_cmd([npm_cmd, "run", "typecheck"], cwd=WORKER_DIR, timeout=60, check=True)
        return "tsc --noEmit passed"

    runner.run(suite, "worker_typecheck", test_typecheck)

    def test_local_integration() -> str:
        proc: subprocess.Popen[bytes] | None = None
        try:
            proc = subprocess.Popen(
                [npx_cmd, "vite", "--host", "127.0.0.1", "--port", str(WORKER_PORT), "--strictPort"],
                cwd=str(WORKER_DIR),
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
            )

            def is_healthy() -> bool:
                if proc and proc.poll() is not None:
                    out = proc.stdout.read().decode("utf-8", errors="replace") if proc.stdout else ""
                    raise RuntimeError(f"worker dev server exited early (rc={proc.returncode}): {out}")
                with urllib.request.urlopen(f"{WORKER_URL}/health", timeout=2) as resp:
                    return resp.status == 200

            wait_until(is_healthy, timeout=25.0, interval=0.5)

            env = os.environ.copy()
            env["WORKER_URL"] = WORKER_URL
            res = run_cmd(["node", "--test", str(WORKER_TEST_FILE)], cwd=WORKER_DIR, env=env, timeout=45, check=True)
            out = res.stdout.decode("utf-8", errors="replace")
            passed = [ln for ln in out.splitlines() if ln.strip().startswith("✔") or "pass " in ln]
            return f"node --test passed ({len(passed)} checks)"
        finally:
            stop_process(proc)

    runner.run(suite, "worker_local_integration", test_local_integration)
