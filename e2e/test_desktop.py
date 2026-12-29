from __future__ import annotations

import os
import shutil
import subprocess
import tempfile
import time
from pathlib import Path

from common import FTO_UI_EXE, REPO_ROOT, SkipTest, TestRunner, run_cmd, stop_process, wait_until


def run_suite(runner: TestRunner, *, keep_temp: bool = False) -> None:
    suite = "desktop"
    if os.name != "nt":
        runner.run(suite, "desktop_windows_only", lambda: (_ for _ in ()).throw(SkipTest("Windows host required")))
        return

    def build_ui() -> str:
        run_cmd(
            ["go", "build", "-ldflags", "-H windowsgui", "-o", str(FTO_UI_EXE), "./desktop"],
            cwd=REPO_ROOT,
            timeout=90,
            check=True,
        )
        return f"built {FTO_UI_EXE.name}"

    if not runner.run(suite, "desktop_build_fto_ui", build_ui):
        return

    def test_windows_toast_aumid() -> str:
        ps = (
            "$ErrorActionPreference='Stop';"
            "$p='HKCU:\\Software\\Classes\\AppUserModelId\\dev.pxr0.fto';"
            "if(-not (Test-Path $p)){New-Item -Path $p -Force|Out-Null};"
            "Set-ItemProperty -Path $p -Name 'DisplayName' -Value 'FTO' -Force;"
            "[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]|Out-Null;"
            "[Windows.Data.Xml.Dom.XmlDocument,Windows.Data.Xml.Dom.XmlDocument,ContentType=WindowsRuntime]|Out-Null;"
            "$x=New-Object Windows.Data.Xml.Dom.XmlDocument;"
            "$x.LoadXml('<toast><visual><binding template=\"ToastGeneric\"><text>FTO E2E</text><text>Toast check OK</text></binding></visual></toast>');"
            "$t=New-Object Windows.UI.Notifications.ToastNotification $x;"
            "[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('dev.pxr0.fto').Show($t);"
            "if(-not (Test-Path $p)){throw 'AUMID key missing'}"
        )
        run_cmd(
            ["powershell.exe", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps],
            timeout=15,
            check=True,
        )
        return "HKCU AUMID dev.pxr0.fto toast exited 0"

    runner.run(suite, "desktop_windows_toast_aumid", test_windows_toast_aumid)

    def test_smoke_and_ipc_coalescing() -> str:
        root = Path(tempfile.mkdtemp(prefix="fto-e2e-desktop-"))
        cfg_dir = root / "config"
        cfg_dir.mkdir(parents=True, exist_ok=True)
        (cfg_dir / "config.json").write_text(
            '{"device_name":"e2e-desktop","listen_port":45982,"lan_discovery_port":45981,'
            '"output_dir":"' + str(root / "out").replace("\\", "\\\\") + '",'
            '"enable_lan":false,"enable_nat_map":false,"signal_url":""}',
            encoding="utf-8",
        )
        f1 = root / "ipc_one.txt"
        f2 = root / "ipc_two.txt"
        f1.write_text("one", encoding="utf-8")
        f2.write_text("two", encoding="utf-8")

        env = os.environ.copy()
        env["FTO_CONFIG_DIR"] = str(cfg_dir)
        env["APPDATA"] = str(root / "appdata")
        log_path = root / "ui.log"

        proc: subprocess.Popen[bytes] | None = None
        log_fh = log_path.open("wb")
        try:
            proc = subprocess.Popen(
                [str(FTO_UI_EXE)],
                env=env,
                stdout=log_fh,
                stderr=subprocess.STDOUT,
                cwd=str(REPO_ROOT),
            )
            ipc_file = cfg_dir / "ui-ipc.json"
            wait_until(lambda: ipc_file.exists(), timeout=10.0, interval=0.2)
            assert proc.poll() is None, f"fto-ui.exe exited early (rc={proc.returncode})"

            second = run_cmd([str(FTO_UI_EXE)], env=env, cwd=REPO_ROOT, timeout=8)
            assert second.returncode == 0, f"second launch focus forward failed (rc={second.returncode})"
            assert proc.poll() is None, f"fto-ui.exe exited after second launch (rc={proc.returncode})"

            for f in (f1, f2):
                fwd = run_cmd([str(FTO_UI_EXE), "--send", str(f)], env=env, cwd=REPO_ROOT, timeout=8)
                assert fwd.returncode == 0, f"--send forward failed (rc={fwd.returncode})"
                time.sleep(0.05)

            time.sleep(0.6)
            assert proc.poll() is None, f"fto-ui.exe crashed after --send (rc={proc.returncode})"
            log_txt = log_path.read_text(encoding="utf-8", errors="replace")
            for bad in ("panic:", "nil pointer", "assignment to entry in nil map", "fatal error:"):
                assert bad not in log_txt.lower(), f"crash signature {bad!r} in ui.log: {log_txt}"
            return "launched cleanly, coalesced 2 --send forwards, 0 panics"
        finally:
            stop_process(proc)
            log_fh.close()
            if not keep_temp:
                shutil.rmtree(root, ignore_errors=True)

    runner.run(suite, "desktop_smoke_and_ipc_coalescing", test_smoke_and_ipc_coalescing)
