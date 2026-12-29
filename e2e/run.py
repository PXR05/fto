#!/usr/bin/env python3
from __future__ import annotations

import argparse
import sys
import time
from pathlib import Path

E2E_DIR = Path(__file__).resolve().parent
if str(E2E_DIR) not in sys.path:
    sys.path.insert(0, str(E2E_DIR))

from common import SkipTest, TestRunner  # noqa: E402
import test_android  # noqa: E402
import test_cli  # noqa: E402
import test_cross_device  # noqa: E402
import test_desktop  # noqa: E402
import test_go_suite  # noqa: E402
import test_worker  # noqa: E402


def main() -> int:
    parser = argparse.ArgumentParser(description="Run FTO modular E2E tests.")
    parser.add_argument(
        "--suite",
        choices=("all", "go", "cli", "desktop", "android", "cross", "worker"),
        default="all",
        help="Which suite to run (default: all)",
    )
    parser.add_argument("--serial", default=None, help="ADB device serial (auto-detected if omitted)")
    parser.add_argument("--remote", default=None, help="Optional SSH user@host for cross-machine CLI test")
    parser.add_argument("--build", action="store_true", help="Rebuild AAR, APK, and install before Android suite")
    parser.add_argument("--keep-temp", action="store_true", help="Keep temporary daemon/config directories")
    args = parser.parse_args()

    runner = TestRunner()
    t0 = time.monotonic()

    suites = ["go", "worker", "cli", "desktop", "android", "cross"] if args.suite == "all" else [args.suite]

    for s in suites:
        print(f"\n--- Suite: {s} ---", flush=True)
        try:
            if s == "go":
                test_go_suite.run_suite(runner)
            elif s == "worker":
                test_worker.run_suite(runner)
            elif s == "cli":
                test_cli.run_suite(runner, remote=args.remote, keep_temp=args.keep_temp)
            elif s == "desktop":
                test_desktop.run_suite(runner, keep_temp=args.keep_temp)
            elif s == "android":
                test_android.run_suite(runner, serial=args.serial, build=args.build)
            elif s == "cross":
                test_cross_device.run_suite(runner, serial=args.serial, keep_temp=args.keep_temp)
        except SkipTest as exc:
            runner.run(s, f"{s}_suite", lambda e=exc: (_ for _ in ()).throw(e))

    total_s = time.monotonic() - t0
    runner.print_summary(total_s)
    return runner.exit_code()


if __name__ == "__main__":
    raise SystemExit(main())
