from __future__ import annotations

import json
import time

from common import (
    ANDROID_MAIN_ACTIVITY,
    ANDROID_PKG,
    ANDROID_SHARE_ACTIVITY,
    AdbClient,
    TempDaemon,
    TestRunner,
    make_valid_png,
    wait_until,
)

DEV_LISTEN_PORT = 45972
DEV_LAN_PORT = 45971


def _android_saved_peers(adb: AdbClient) -> list[dict]:
    txt = adb.run_as("cat files/fto/peers.json 2>/dev/null || echo '[]'").strip()
    if not txt or txt == "null":
        return []
    return json.loads(txt)


def run_suite(runner: TestRunner, *, serial: str | None = None, keep_temp: bool = False) -> None:
    suite = "cross"
    adb = AdbClient(serial)
    desktop_name = "e2e-cross-win"
    created_media: list[str] = []
    created_bundle_dirs: list[str] = []

    adb.clear_logcat()
    adb.wake_screen()
    adb.shell(f"am force-stop {ANDROID_PKG}")
    adb.run_as("rm -f files/fto/peers.json")
    adb.shell(f"am start -W -n {ANDROID_MAIN_ACTIVITY}", timeout=20, check=True)

    with TempDaemon(
        desktop_name,
        DEV_LISTEN_PORT,
        DEV_LAN_PORT,
        no_signal=True,
        policy="ask",
        keep_temp=keep_temp,
    ) as d_win:
        phone_id = ""
        phone_name = ""
        try:
            def test_lan_discovery() -> str:
                nonlocal phone_id, phone_name
                peer = d_win.wait_for_peer(lambda p: p.get("online") and len(p.get("addrs", [])) >= 1, timeout=18)
                phone_id = peer["id"]
                phone_name = peer["name"]
                return f"discovered {phone_name} ({len(peer['addrs'])} addrs: {', '.join(peer['addrs'])})"

            if not runner.run(suite, "cross_lan_discovery", test_lan_discovery):
                return

            def test_direct_p2p_trust() -> str:
                assert adb.tap_text("Peers", timeout=10), "could not tap Peers tab"

                d_win.cli("peer", "trust", phone_name, check=True)

                wait_until(
                    lambda: any(p.get("trust_state") == "pending_inbound" for p in _android_saved_peers(adb)),
                    timeout=10,
                )

                trust_notif = wait_until(
                    lambda: next(
                        (n for n in adb.parse_notifications(ANDROID_PKG) if n.channel == "fto_trust"),
                        None,
                    ),
                    timeout=8,
                    interval=0.5,
                )
                assert trust_notif.importance == 4, f"expected importance=4, got {trust_notif.importance}"
                assert trust_notif.action_count >= 2, f"expected >=2 actions, got {trust_notif.action_count}"

                if not adb.tap_text("Accept", timeout=12):
                    texts = adb.list_texts(adb.dump_ui_xml())
                    raise AssertionError(f"in-app Accept button not found; visible texts={texts}")

                wait_until(
                    lambda: any(p.get("id") == phone_id and p.get("trust_state") == "mutual" and p.get("trusted") for p in d_win.saved_peers()),
                    timeout=10,
                )
                wait_until(
                    lambda: any(p.get("trust_state") == "mutual" and p.get("trusted") for p in _android_saved_peers(adb)),
                    timeout=10,
                )
                return "fto_trust notif + in-app Accept -> mutual on both sides"

            if not runner.run(suite, "cross_direct_p2p_trust", test_direct_p2p_trust):
                return

            def test_trust_tier_self() -> str:
                assert adb.tap_text(desktop_name, timeout=8), f"peer row {desktop_name} not found"
                assert adb.tap_text("Self", timeout=8), "Self tier button not found"
                wait_until(
                    lambda: any(p.get("trust_tier") == "self" for p in _android_saved_peers(adb)),
                    timeout=8,
                )
                d_win.cli("peer", "tier", phone_name, "self", check=True)
                assert any(p.get("id") == phone_id and p.get("trust_tier") == "self" for p in d_win.saved_peers())
                return "both sides set to tier=self"

            runner.run(suite, "cross_trust_tier_self", test_trust_tier_self)

            def test_reverse_android_to_desktop_direct_share() -> str:
                marker = f"fto-e2e-rev-{int(time.time())}"
                desktop_full_id = d_win.full_peer_id()
                events, close_sse = d_win.start_sse_listener()
                try:
                    out = adb.shell(
                        f"am start -W -a android.intent.action.SEND -t text/plain "
                        f"--es android.intent.extra.TEXT '{marker}' "
                        f"--es android.intent.extra.shortcut.ID '{desktop_full_id}' "
                        f"-n {ANDROID_SHARE_ACTIVITY}",
                        timeout=15,
                        check=True,
                    )
                    assert "Status: ok" in out, f"Direct Share reverse intent failed: {out}"

                    def find_received() -> dict | None:
                        for ev in list(events):
                            if ev.get("type") != "transfer_progress":
                                continue
                            data = ev.get("data") or {}
                            if (
                                data.get("direction") == "receive"
                                and data.get("state") == "completed"
                                and data.get("payload_type") == "text"
                                and data.get("text_content") == marker
                            ):
                                return data
                        return None

                    got = wait_until(find_received, timeout=18.0, interval=0.3)
                    return f"Android -> Desktop Direct Share OK (tier={got.get('peer_trust_tier')})"
                finally:
                    close_sse()
                    adb.shell(f"am start -W -n {ANDROID_MAIN_ACTIVITY}", timeout=15)

            runner.run(suite, "cross_reverse_android_to_desktop_direct_share", test_reverse_android_to_desktop_direct_share)

            def _wait_complete_notif(expected_text_substr: str, timeout: float = 12.0):
                def find():
                    for n in adb.parse_notifications(ANDROID_PKG):
                        if n.channel == "fto_complete_v2" and (
                            expected_text_substr.lower() in n.text.lower()
                            or expected_text_substr.lower() in n.title.lower()
                        ):
                            return n
                    return None
                return wait_until(find, timeout=timeout, interval=0.5)

            def test_inline_text() -> str:
                marker = f"fto-e2e-text-{int(time.time())}"
                d_win.cli("send", phone_name, "--text", marker, check=True)
                n = _wait_complete_notif(marker)
                assert n.importance == 4, f"expected importance=4, got {n.importance}"
                assert n.action_count >= 1, f"expected Copy action, got {n.action_count}"
                return f"notif id={n.notif_id}, actions={n.actions or n.action_count}"

            runner.run(suite, "cross_inline_text", test_inline_text)

            def test_inline_url() -> str:
                url = "https://fto.pxr0.dev"
                d_win.cli("send", phone_name, "--url", url, check=True)
                n = _wait_complete_notif("fto.pxr0.dev")
                assert n.importance == 4, f"expected importance=4, got {n.importance}"
                assert n.action_count >= 2, f"expected Open Link + Copy actions, got {n.action_count}"
                return f"notif id={n.notif_id}, actions={n.actions or n.action_count}"

            runner.run(suite, "cross_inline_url", test_inline_url)

            def test_png_mediastore() -> str:
                assert d_win.root is not None
                png_name = f"fto_e2e_{int(time.time())}.png"
                png_bytes = make_valid_png(12, 12)
                src = d_win.root / png_name
                src.write_bytes(png_bytes)
                created_media.append(f"/sdcard/Pictures/FTO/{png_name}")
                d_win.cli("send", phone_name, str(src), check=True)

                remote_path = f"/sdcard/Pictures/FTO/{png_name}"
                wait_until(lambda: adb.shell(f"test -f '{remote_path}' && stat -c%s '{remote_path}'").strip() == str(len(png_bytes)), timeout=12)
                n = _wait_complete_notif(png_name)
                assert n.action_count >= 2, f"expected Open + Share actions, got {n.action_count}"
                return f"saved {remote_path} ({len(png_bytes)} B), actions={n.actions or n.action_count}"

            runner.run(suite, "cross_png_mediastore", test_png_mediastore)

            def test_multifile_bundle() -> str:
                assert d_win.root is not None
                tag = int(time.time())
                f1 = d_win.root / f"e2e_a_{tag}.txt"
                f2 = d_win.root / f"e2e_b_{tag}.txt"
                f1.write_text(f"bundle-alpha-{tag}", encoding="utf-8")
                f2.write_text(f"bundle-beta-{tag}", encoding="utf-8")
                d_win.cli("send", phone_name, str(f1), str(f2), check=True)

                def find_bundle_dir() -> str | None:
                    out = adb.shell(f"find /sdcard/Download/FTO -name '{f1.name}' 2>/dev/null || true").strip()
                    if not out:
                        return None
                    return out.splitlines()[0].rsplit("/", 1)[0]

                bdir = wait_until(find_bundle_dir, timeout=15, interval=0.5)
                created_bundle_dirs.append(bdir)
                c1 = adb.shell(f"cat '{bdir}/{f1.name}'").strip()
                c2 = adb.shell(f"cat '{bdir}/{f2.name}'").strip()
                assert c1 == f"bundle-alpha-{tag}", f"mismatch in {f1.name}: {c1!r}"
                assert c2 == f"bundle-beta-{tag}", f"mismatch in {f2.name}: {c2!r}"
                return f"verified both files in {bdir}"

            runner.run(suite, "cross_multifile_bundle", test_multifile_bundle)

            def test_logcat_audit() -> str:
                bad = adb.audit_logcat(ANDROID_PKG)
                assert not bad, "logcat errors:\n" + "\n".join(bad[:10])
                return "0 crashes, 0 FTO errors"

            runner.run(suite, "cross_logcat_audit", test_logcat_audit)
        finally:
            for p in created_media:
                adb.shell(f"rm -f '{p}' 2>/dev/null || true")
            for bdir in created_bundle_dirs:
                if bdir.startswith("/sdcard/Download/FTO/"):
                    adb.shell(f"rm -rf '{bdir}' 2>/dev/null || true")
            adb.shell("rm -f /sdcard/fto_e2e_ui.xml 2>/dev/null || true")
            adb.run_as("rm -f files/fto/peers.json")
