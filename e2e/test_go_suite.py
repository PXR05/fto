from __future__ import annotations

import json

from common import REPO_ROOT, TestRunner, run_cmd

REQUIRED_TESTS = (
    "TestTrack2TrustHandshakeAndTiers",
    "TestTrack2ContentAwareOptimisticAnd0RTTFallback",
    "TestTrack2DirectQUICTrustNoSignaler",
    "TestSingleInstanceCoalescing300ms",
    "TestComputeBLEBeaconRotationAndSkew",
    "TestClassifyP2PAndRejectLinkLocal",
)


def run_suite(runner: TestRunner) -> None:
    suite = "go"
    passed_tests: set[str] = set()
    failed_tests: list[str] = []
    pkg_failures: list[str] = []
    pkg_passes: int = 0

    def run_all_go_tests() -> str:
        nonlocal pkg_passes
        res = run_cmd(["go", "test", "-count=1", "-timeout", "60s", "-json", "./..."], cwd=REPO_ROOT, timeout=90)
        raw_lines = res.stdout.decode("utf-8", errors="replace").splitlines()
        for line in raw_lines:
            line = line.strip()
            if not line.startswith("{"):
                continue
            try:
                ev = json.loads(line)
            except json.JSONDecodeError:
                continue
            action = ev.get("Action")
            test_name = ev.get("Test")
            pkg = ev.get("Package", "")
            if test_name:
                if action == "pass":
                    passed_tests.add(test_name)
                elif action == "fail":
                    failed_tests.append(f"{pkg}:{test_name}")
            else:
                if action == "pass":
                    pkg_passes += 1
                elif action == "fail":
                    pkg_failures.append(pkg)
        if res.returncode != 0:
            err = res.stderr.decode("utf-8", errors="replace").strip()
            raise AssertionError(
                f"go test failed (rc={res.returncode}), failed={failed_tests or pkg_failures} {err}"
            )
        return f"{pkg_passes} packages, {len(passed_tests)} tests passed"

    runner.run(suite, "go_test_all_packages", run_all_go_tests)

    def verify_required_tests() -> str:
        missing = [t for t in REQUIRED_TESTS if t not in passed_tests]
        if missing:
            raise AssertionError(f"required tests did not pass: {', '.join(missing)}")
        return f"verified {len(REQUIRED_TESTS)} required tests"

    runner.run(suite, "go_required_track2_and_ipc_tests", verify_required_tests)
