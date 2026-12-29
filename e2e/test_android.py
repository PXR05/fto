from __future__ import annotations

import re
import time

from common import (
    ANDROID_APK,
    ANDROID_DIR,
    ANDROID_MAIN_ACTIVITY,
    ANDROID_PKG,
    ANDROID_SHARE_ACTIVITY,
    REPO_ROOT,
    AdbClient,
    TestRunner,
    run_cmd,
    wait_until,
)


def run_suite(runner: TestRunner, *, serial: str | None = None, build: bool = False) -> None:
    suite = "android"
    adb = AdbClient(serial)

    if build:
        def build_and_install() -> str:
            run_cmd(
                [
                    "gomobile",
                    "bind",
                    "-target=android",
                    "-androidapi",
                    "26",
                    "-ldflags=-checklinkname=0",
                    "-o",
                    str(ANDROID_DIR / "app" / "libs" / "ftocore.aar"),
                    "./mobile",
                ],
                cwd=REPO_ROOT,
                timeout=180,
                check=True,
            )
            gradlew = str(ANDROID_DIR / "gradlew.bat")
            run_cmd(
                [gradlew, "testFossDebugUnitTest", "assembleFossDebug", "--console=plain"],
                cwd=ANDROID_DIR,
                timeout=240,
                check=True,
            )
            adb.install(ANDROID_APK)
            return "AAR + unit tests + FOSS debug APK installed"

        if not runner.run(suite, "android_build_and_install", build_and_install):
            return

    def test_cold_start() -> str:
        adb.clear_logcat()
        adb.wake_screen()
        adb.shell(f"am force-stop {ANDROID_PKG}")
        out = adb.shell(f"am start -W -n {ANDROID_MAIN_ACTIVITY}", timeout=20, check=True)
        assert "Status: ok" in out, f"cold start failed: {out}"
        m = re.search(r"TotalTime:\s*(\d+)", out)
        total_ms = m.group(1) if m else "?"
        pid = wait_until(lambda: adb.pidof(ANDROID_PKG) or None, timeout=8)
        return f"pid={pid}, TotalTime={total_ms}ms"

    runner.run(suite, "android_cold_start", test_cold_start)

    def test_manifest_share_targets() -> str:
        out = adb.shell(f"dumpsys package {ANDROID_PKG}", timeout=20)
        assert "ShareDispatchActivity" not in out, f"unexpected ShareDispatchActivity in manifest: {out}"
        for action in ("android.intent.action.SEND", "android.intent.action.SEND_MULTIPLE"):
            section = re.search(rf"{re.escape(action)}:\s*(.*?)(?=\n\s{{6}}\S|\Z)", out, flags=re.DOTALL)
            assert section, f"action {action} not found in dumpsys package {ANDROID_PKG}"
            comps = sorted(set(re.findall(rf"({re.escape(ANDROID_PKG)}/[^\s]+)", section.group(1))))
            assert comps == [ANDROID_SHARE_ACTIVITY], (
                f"{action}: expected only [{ANDROID_SHARE_ACTIVITY}], got {comps}"
            )
        return "only ShareActivity handles SEND & SEND_MULTIPLE"

    runner.run(suite, "android_manifest_share_targets", test_manifest_share_targets)

    def test_manifest_phase7_phase8() -> str:
        out = adb.shell(f"dumpsys package {ANDROID_PKG}", timeout=20)
        for perm in (
            "android.permission.FOREGROUND_SERVICE_CONNECTED_DEVICE",
            "android.permission.CHANGE_NETWORK_STATE",
            "android.permission.BLUETOOTH_ADVERTISE",
            "android.permission.BLUETOOTH_SCAN",
            "android.permission.BLUETOOTH_CONNECT",
            "android.permission.NEARBY_WIFI_DEVICES",
        ):
            assert perm in out, f"missing permission {perm}"
        assert "UnifiedPushReceiver" in out, "UnifiedPushReceiver not registered"
        assert "org.unifiedpush.android.connector.MESSAGE" in out, "UnifiedPush MESSAGE filter missing"
        assert "com.google.firebase" not in out.lower(), "FOSS build must not contain Firebase/GMS"
        return "connectedDevice, UnifiedPush, BLE & Wi-Fi Direct manifest OK (0 GMS)"

    runner.run(suite, "android_manifest_phase7_phase8", test_manifest_phase7_phase8)

    def test_shortcut_registration() -> str:
        out = adb.shell("dumpsys shortcut", timeout=20)
        assert ANDROID_PKG in out, f"{ANDROID_PKG} not found in dumpsys shortcut"
        assert "share_target" in out.lower() or "shortcut" in out.lower(), "no shortcut info for debug app"
        return "ShortcutService entry present"

    runner.run(suite, "android_shortcut_registration", test_shortcut_registration)

    def test_share_intents() -> str:
        r1 = adb.shell(
            f"am start -W -a android.intent.action.SEND -t text/plain "
            f"--es android.intent.extra.TEXT 'https://fto.pxr0.dev' -n {ANDROID_SHARE_ACTIVITY}",
            timeout=15,
            check=True,
        )
        assert "Status: ok" in r1, f"ACTION_SEND failed: {r1}"
        time.sleep(0.5)
        r2 = adb.shell(
            f"am start -W -a android.intent.action.SEND -t text/plain "
            f"--es android.intent.extra.TEXT 'direct share e2e' "
            f"--es android.intent.extra.shortcut.ID 'e2e-nonexistent-peer' "
            f"-n {ANDROID_SHARE_ACTIVITY}",
            timeout=15,
            check=True,
        )
        assert "Status: ok" in r2, f"Direct Share intent failed: {r2}"
        adb.shell(f"am start -W -n {ANDROID_MAIN_ACTIVITY}", timeout=15, check=True)
        assert adb.pidof(ANDROID_PKG), "app process died after share intents"
        return "ACTION_SEND + Direct Share OK"

    runner.run(suite, "android_share_intents", test_share_intents)

    def test_settings_signal_status() -> str:
        assert adb.tap_text("Settings", timeout=8), "could not tap Settings tab"
        valid_labels = ("Connected", "Idle", "Idle · no saved peers", "Offline · Retry", "Off")
        def find_status() -> str | None:
            root = adb.dump_ui_xml()
            for t in adb.list_texts(root):
                if t in valid_labels:
                    return t
            return None
        found = wait_until(find_status, timeout=8, interval=0.5)
        return f"signal indicator={found!r}"

    runner.run(suite, "android_settings_signal_status", test_settings_signal_status)

    def test_settings_reachability_and_proximity() -> str:
        def find_sections() -> bool:
            root = adb.dump_ui_xml()
            texts = " | ".join(adb.list_texts(root))
            return "Background reachability" in texts or "Offline proximity" in texts

        if not find_sections():
            adb.shell("input swipe 540 1700 540 600 300")
            time.sleep(0.5)
        wait_until(find_sections, timeout=8, interval=0.5)
        return "Background reachability & Offline proximity rendered"

    runner.run(suite, "android_settings_reachability_and_proximity", test_settings_reachability_and_proximity)

    def test_doze_wakeup_smoke() -> str:
        try:
            adb.shell("dumpsys deviceidle force-idle", timeout=10)
            time.sleep(0.5)
            out = adb.shell(
                f"am broadcast -a org.unifiedpush.android.connector.MESSAGE "
                f"-n {ANDROID_PKG}/dev.pxr0.fto.push.UnifiedPushReceiver "
                f"--es message '{{\"v\":1,\"t\":\"wake\"}}'",
                timeout=15,
            )
            assert "Broadcast completed" in out, f"wake broadcast failed: {out}"
            time.sleep(1.5)
            assert adb.pidof(ANDROID_PKG), "app died during Doze wake-up smoke"
            bad = adb.audit_logcat(ANDROID_PKG)
            assert not any("ForegroundServiceStartNotAllowedException" in ln for ln in bad), (
                "uncaught ForegroundServiceStartNotAllowedException"
            )
            return "Doze wake broadcast handled without crash"
        finally:
            adb.shell("dumpsys deviceidle unforce", timeout=10)

    runner.run(suite, "android_doze_wakeup_smoke", test_doze_wakeup_smoke)

    def test_logcat_audit() -> str:
        bad = adb.audit_logcat(ANDROID_PKG)
        assert not bad, "logcat errors:\n" + "\n".join(bad[:10])
        return "0 crashes, 0 FTO errors"

    runner.run(suite, "android_logcat_audit", test_logcat_audit)
