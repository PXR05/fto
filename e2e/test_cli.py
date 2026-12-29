from __future__ import annotations

import datetime
import json
import os
import shutil
import subprocess
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from typing import Any

from common import (
    FTO_EXE,
    REPO_ROOT,
    SkipTest,
    TempDaemon,
    TestRunner,
    run_cmd,
    sha256_bytes,
    sha256_file,
    stop_process,
    wait_until,
)

CLI_PORT_A = 45979
CLI_PORT_B = 45980
CLI_LAN_PORT = 45978


def _build_fto_exe(build_remote: bool) -> Path | None:
    run_cmd(["go", "build", "-o", str(FTO_EXE), "."], cwd=REPO_ROOT, timeout=60, check=True)
    if not build_remote:
        return None
    linux_bin = Path(tempfile.gettempdir()) / "fto-e2e-linux-amd64"
    env = os.environ.copy()
    env["GOOS"] = "linux"
    env["GOARCH"] = "amd64"
    run_cmd(["go", "build", "-o", str(linux_bin), "."], cwd=REPO_ROOT, env=env, timeout=60, check=True)
    return linux_bin


def _collect_all_files(root: Path) -> list[Path]:
    return [p for p in root.rglob("*") if p.is_file()]


def _run_remote_cli_checks(runner: TestRunner, remote: str, linux_bin: Path, keep_temp: bool) -> None:
    suite = "cli"
    remote_dir = f"/tmp/fto-e2e-{int(time.time())}"
    remote_bin = f"{remote_dir}/fto"
    remote_out = f"{remote_dir}/output"
    remote_cfg = f"{remote_dir}/config"
    local_name = "e2e-lenovo"
    remote_name = "e2e-remote"

    def ssh(cmd: str, timeout: float = 30, check: bool = True) -> str:
        res = run_cmd(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", remote, cmd], timeout=timeout, check=check)
        return res.stdout.decode("utf-8", errors="replace")

    with TempDaemon(
        local_name,
        CLI_PORT_A,
        CLI_LAN_PORT,
        no_signal=True,
        enable_lan=False,
        discoverable=False,
        keep_temp=keep_temp,
    ) as d_local:
        try:
            ssh(f"mkdir -p {remote_cfg} {remote_out}")
            run_cmd(["scp", "-q", str(linux_bin), f"{remote}:{remote_bin}"], timeout=60, check=True)
            ssh(f"chmod +x {remote_bin}")
            ssh(
                f"FTO_CONFIG_DIR={remote_cfg} nohup {remote_bin} daemon run -name {remote_name} "
                f"-port {CLI_PORT_B} -output {remote_out} -policy ask -no-signal -no-lan -no-upnp "
                f">{remote_dir}/daemon.log 2>&1 < /dev/null &"
            )
            wait_until(
                lambda: "running" in ssh(f"FTO_CONFIG_DIR={remote_cfg} {remote_bin} daemon status", check=False).lower(),
                timeout=10,
            )

            def r_cli(args: str, check: bool = True) -> str:
                return ssh(f"FTO_CONFIG_DIR={remote_cfg} {remote_bin} {args}", check=check)

            pair_out = r_cli("pair")
            ticket = [ln.strip() for ln in pair_out.splitlines() if ln.strip().startswith("ftp:")][0]
            local_ticket = [
                ln.strip() for ln in d_local.cli("pair", check=True).stdout.decode().splitlines() if ln.strip().startswith("ftp:")
            ][0]

            def remote_trust_and_send() -> str:
                d_local.cli("peer", "add", ticket, "--name", remote_name, check=True)
                r_cli(f"peer add {local_ticket} --name {local_name}")
                wait_until(
                    lambda: any(p.get("trust_state") == "mutual" for p in d_local.saved_peers()),
                    timeout=10,
                )
                d_local.cli("peer", "tier", remote_name, "self", check=True)
                r_cli(f"peer tier {local_name} self")
                payload = f"remote-e2e-{time.time()}".encode()
                src = d_local.root / "remote_test.txt"  # type: ignore[operator]
                src.write_bytes(payload)
                d_local.cli("send", remote_name, str(src), check=True)
                got_sha = ssh(f"sha256sum {remote_out}/{local_name}/remote_test.txt").split()[0]
                assert got_sha == sha256_bytes(payload), f"sha mismatch: {got_sha}"
                return f"remote verified via {remote}"

            runner.run(suite, "cli_remote_cross_host_trust_and_send", remote_trust_and_send)
        finally:
            ssh(f"FTO_CONFIG_DIR={remote_cfg} {remote_bin} daemon stop >/dev/null 2>&1 || true", check=False)
            if not keep_temp:
                ssh(f"rm -rf {remote_dir}", check=False)
            try:
                linux_bin.unlink(missing_ok=True)
            except OSError:
                pass


def run_suite(runner: TestRunner, *, remote: str | None = None, keep_temp: bool = False) -> None:
    suite = "cli"
    linux_bin: Path | None = None

    def build_binaries() -> str:
        nonlocal linux_bin
        linux_bin = _build_fto_exe(bool(remote))
        return "built fto.exe" + (" + linux/amd64" if linux_bin else "")

    if not runner.run(suite, "cli_build_fto", build_binaries):
        return

    def check_help_flags() -> str:
        res = run_cmd([str(FTO_EXE), "send", "--help"], cwd=REPO_ROOT, timeout=10)
        txt = (res.stdout + res.stderr).decode("utf-8", errors="replace")
        for flag in ("-to", "-text", "-url", "-name"):
            assert flag in txt, f"missing flag {flag} in fto send --help"
        pres = run_cmd([str(FTO_EXE), "peer"], cwd=REPO_ROOT, timeout=10)
        ptxt = (pres.stdout + pres.stderr).decode("utf-8", errors="replace")
        for sub in ("add", "trust", "tier", "accept", "decline", "rm", "set"):
            assert sub in ptxt, f"missing subcommand {sub} in fto peer usage"
        return "all send flags & peer subcommands present"

    runner.run(suite, "cli_help_flags_and_subcommands", check_help_flags)

    name_a = "e2e-cli-a"
    name_b = "e2e-cli-b"
    da = TempDaemon(name_a, CLI_PORT_A, CLI_LAN_PORT, no_signal=True, policy="ask", keep_temp=keep_temp)
    db = TempDaemon(name_b, CLI_PORT_B, CLI_LAN_PORT, no_signal=True, policy="ask", keep_temp=keep_temp)
    with ThreadPoolExecutor(max_workers=2) as pool:
        fa = pool.submit(da.__enter__)
        fb = pool.submit(db.__enter__)
        fa.result()
        fb.result()
    try:
        id_a = da.peer_id()
        id_b = db.peer_id()
        peer_a_fp = ""
        peer_b_fp = ""

        def test_lan_discovery() -> str:
            nonlocal peer_a_fp, peer_b_fp
            pb = da.wait_for_peer(lambda p: p.get("name") == name_b and p.get("online"), timeout=15)
            pa = db.wait_for_peer(lambda p: p.get("name") == name_a and p.get("online"), timeout=15)
            peer_b_fp = pb["id"]
            peer_a_fp = pa["id"]
            assert pb.get("addrs"), f"{name_b} has no discovered addrs"
            return f"discovered {id_a} <-> {id_b}"

        if not runner.run(suite, "cli_lan_discovery", test_lan_discovery):
            return

        def test_trust_decline() -> str:
            da.cli("peer", "trust", name_b, check=True)
            db.wait_for_peer(lambda p: p.get("id") == peer_a_fp and p.get("trust_state") == "pending_inbound", timeout=8)
            db.cli("peer", "decline", peer_a_fp, check=True)
            wait_until(lambda: not any(p.get("id") == peer_b_fp for p in da.saved_peers()), timeout=8)
            assert not any(p.get("id") == peer_a_fp for p in db.saved_peers()), "declined peer still saved on B"
            return "decline removed pending peer on both sides"

        runner.run(suite, "cli_direct_trust_and_decline", test_trust_decline)

        def test_trust_accept_mutual() -> str:
            da.cli("peer", "trust", name_b, check=True)
            da_peer = da.saved_peers()[0]
            assert da_peer["trust_state"] == "pending_outbound", f"expected pending_outbound, got {da_peer}"
            db.wait_for_peer(lambda p: p.get("id") == peer_a_fp and p.get("trust_state") == "pending_inbound", timeout=8)
            db.cli("peer", "accept", peer_a_fp, check=True)
            wait_until(
                lambda: any(p.get("id") == peer_b_fp and p.get("trust_state") == "mutual" and p.get("trusted") for p in da.saved_peers()),
                timeout=8,
            )
            assert any(p.get("id") == peer_a_fp and p.get("trust_state") == "mutual" and p.get("trusted") for p in db.saved_peers())
            return "both sides mutual"

        if not runner.run(suite, "cli_direct_trust_and_accept_mutual", test_trust_accept_mutual):
            return

        def test_inbox_ask_reject_and_accept() -> str:
            assert da.root is not None and db.output_dir is not None

            def wait_inbox_id() -> str | None:
                res = db.cli("inbox", timeout=5)
                for ln in res.stdout.decode("utf-8", errors="replace").splitlines():
                    ln = ln.strip()
                    if ln and not ln.lower().startswith("inbox is empty"):
                        return ln.split()[0]
                return None

            def send_and_handle_inbox(filename: str, payload: bytes, action: str) -> int:
                assert da.root is not None
                src = da.root / filename
                src.write_bytes(payload)
                proc = subprocess.Popen(
                    [str(FTO_EXE), "send", name_b, str(src)],
                    env=da.env,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                    cwd=str(REPO_ROOT),
                )
                try:
                    item_id = wait_until(wait_inbox_id, timeout=8.0, interval=0.2)
                    db.cli("inbox", action, item_id, check=True)
                    return proc.wait(timeout=10)
                finally:
                    stop_process(proc)

            rej_rc = send_and_handle_inbox("inbox_reject.txt", b"should be rejected", "reject")
            assert rej_rc != 0, f"expected rejected send to fail, got rc={rej_rc}"
            assert not (db.output_dir / "inbox_reject.txt").exists(), "rejected file was written to disk"

            acc_payload = b"accepted via cli inbox"
            acc_rc = send_and_handle_inbox("inbox_accept.txt", acc_payload, "accept")
            assert acc_rc == 0, f"expected accepted send to succeed, got rc={acc_rc}"
            dest = db.output_dir / "inbox_accept.txt"
            wait_until(lambda: dest.exists(), timeout=5)
            assert sha256_file(dest) == sha256_bytes(acc_payload), "accepted file SHA-256 mismatch"

            return "inbox reject blocked write & accept matched SHA-256"

        runner.run(suite, "cli_inbox_ask_reject_and_accept", test_inbox_ask_reject_and_accept)

        def test_trust_tiers() -> str:
            for tier, expect_auto in (("trusted", True), ("ask", False), ("self", True)):
                da.cli("peer", "tier", name_b, tier, check=True)
                db.cli("peer", "tier", name_a, tier, check=True)
                pa = [p for p in db.saved_peers() if p["id"] == peer_a_fp][0]
                assert pa["trust_tier"] == tier and pa["auto_accept"] is expect_auto, f"unexpected peer state: {pa}"
            return "verified trusted -> ask -> self"

        runner.run(suite, "cli_trust_tiers", test_trust_tiers)

        def test_positional_file_send() -> str:
            assert da.root is not None and db.output_dir is not None
            payload = os.urandom(64 * 1024 + 17)
            src = da.root / "positional.bin"
            src.write_bytes(payload)
            da.cli("send", name_b, str(src), check=True)
            dest = db.output_dir / name_a / "positional.bin"
            wait_until(lambda: dest.exists(), timeout=8)
            assert sha256_file(dest) == sha256_bytes(payload), "SHA-256 mismatch"
            return f"{len(payload)} bytes SHA-256 OK"

        runner.run(suite, "cli_send_positional_file", test_positional_file_send)

        def test_inline_text_and_url() -> str:
            assert db.output_dir is not None
            before = set(_collect_all_files(db.output_dir))
            da.cli("send", name_b, "--text", "hello inline e2e text", check=True)
            da.cli("send", name_b, "--url", "https://fto.pxr0.dev", check=True)
            time.sleep(0.4)
            after = set(_collect_all_files(db.output_dir))
            new_files = after - before
            assert not new_files, f"inline text/url unexpectedly wrote files: {new_files}"
            return "0 files written to disk"

        runner.run(suite, "cli_send_inline_text_and_url", test_inline_text_and_url)

        def test_stdin_pipe_send() -> str:
            assert db.output_dir is not None
            payload = b"piped stdin content for fto e2e\n"
            da.cli("send", name_b, "-", "--name", "piped.txt", input_bytes=payload, check=True)
            dest = db.output_dir / name_a / "piped.txt"
            wait_until(lambda: dest.exists(), timeout=8)
            assert sha256_file(dest) == sha256_bytes(payload), "piped SHA-256 mismatch"
            return "piped.txt SHA-256 OK"

        runner.run(suite, "cli_send_stdin_pipe", test_stdin_pipe_send)

        def test_multifile_bundle() -> str:
            assert da.root is not None and db.output_dir is not None
            f1 = da.root / "bundle_one.txt"
            f2 = da.root / "bundle_two.txt"
            f1.write_text("alpha bundle", encoding="utf-8")
            f2.write_text("beta bundle", encoding="utf-8")
            da.cli("send", name_b, str(f1), str(f2), check=True)
            today = datetime.date.today().isoformat() + "_"
            parent = db.output_dir / name_a
            bundle_dirs = [p for p in parent.iterdir() if p.is_dir() and p.name.startswith(today)]
            assert bundle_dirs, f"no dated bundle folder under {parent}"
            bdir = bundle_dirs[0]
            assert (bdir / "bundle_one.txt").read_text(encoding="utf-8") == "alpha bundle"
            assert (bdir / "bundle_two.txt").read_text(encoding="utf-8") == "beta bundle"
            return f"extracted {bdir.name}"

        runner.run(suite, "cli_send_multifile_bundle", test_multifile_bundle)

        def test_compressed_nested_folder() -> str:
            assert da.root is not None and db.output_dir is not None
            proj = da.root / "nested_proj"
            (proj / "sub1").mkdir(parents=True, exist_ok=True)
            (proj / "sub2").mkdir(parents=True, exist_ok=True)
            p1 = b"nested file alpha\n" * 128
            p2 = b"nested file beta\n" * 128
            (proj / "sub1" / "a.txt").write_bytes(p1)
            (proj / "sub2" / "b.txt").write_bytes(p2)
            da.cli("send", "--compress", name_b, str(proj), check=True)
            parent = db.output_dir / name_a
            matches_a = list(parent.rglob("sub1/a.txt"))
            matches_b = list(parent.rglob("sub2/b.txt"))
            assert matches_a and matches_b, f"nested files missing under {parent}: {list(parent.rglob('*'))}"
            assert sha256_file(matches_a[0]) == sha256_bytes(p1), "sub1/a.txt SHA-256 mismatch"
            assert sha256_file(matches_b[0]) == sha256_bytes(p2), "sub2/b.txt SHA-256 mismatch"
            return f"compressed nested folder OK ({matches_a[0].relative_to(parent)})"

        runner.run(suite, "cli_send_compressed_nested_folder", test_compressed_nested_folder)

        def test_reverse_direction_send() -> str:
            assert db.root is not None and da.output_dir is not None
            payload = b"reverse direction payload B->A"
            src = db.root / "reverse.txt"
            src.write_bytes(payload)
            db.cli("send", name_a, str(src), check=True)
            dest = da.output_dir / name_b / "reverse.txt"
            wait_until(lambda: dest.exists(), timeout=8)
            assert sha256_file(dest) == sha256_bytes(payload), "reverse SHA-256 mismatch"
            return "B -> A SHA-256 OK"

        runner.run(suite, "cli_send_reverse_direction", test_reverse_direction_send)

        def test_peer_rm_revoke() -> str:
            da.cli("peer", "rm", name_b, check=True)
            wait_until(lambda: not any(p.get("id") == peer_a_fp for p in db.saved_peers()), timeout=8)
            assert not any(p.get("id") == peer_b_fp for p in da.saved_peers())
            return "revoked cleanly on both sides"

        runner.run(suite, "cli_peer_rm_revoke", test_peer_rm_revoke)
    finally:
        db.__exit__(None, None, None)
        da.__exit__(None, None, None)

    def test_one_off_ticket_transfer() -> str:
        tmp = Path(tempfile.mkdtemp(prefix="fto-e2e-oneoff-"))
        recv_out = tmp / "recv"
        recv_out.mkdir(parents=True, exist_ok=True)
        payload = os.urandom(32 * 1024 + 9)
        src = tmp / "oneoff_src.bin"
        src.write_bytes(payload)

        sender: subprocess.Popen[bytes] | None = None
        try:
            sender = subprocess.Popen(
                [
                    str(FTO_EXE),
                    "send",
                    "-no-signal",
                    "-no-upnp",
                    "-include-loopback",
                    str(src),
                ],
                stdin=subprocess.PIPE,
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                cwd=str(REPO_ROOT),
            )
            assert sender.stdout is not None
            ticket = ""
            deadline = time.monotonic() + 12.0
            while time.monotonic() < deadline:
                ln = sender.stdout.readline().decode("utf-8", errors="replace").strip()
                if not ln:
                    if sender.poll() is not None:
                        break
                    continue
                if ln.startswith("fto:"):
                    ticket = ln
                    break
            assert ticket, "did not capture offer ticket (fto:...) from one-off sender"

            run_cmd(
                [
                    str(FTO_EXE),
                    "receive",
                    "-no-signal",
                    "-no-upnp",
                    "-include-loopback",
                    "-yes",
                    "-output",
                    str(recv_out),
                    ticket,
                ],
                cwd=REPO_ROOT,
                timeout=20,
                check=True,
            )
            rc = sender.wait(timeout=10)
            assert rc == 0, f"one-off sender exited rc={rc}"
            dest = recv_out / "oneoff_src.bin"
            assert dest.exists(), "received one-off file missing"
            assert sha256_file(dest) == sha256_bytes(payload), "one-off SHA-256 mismatch"
            return f"offer ticket transfer OK ({len(payload)} bytes)"
        finally:
            stop_process(sender)
            if not keep_temp:
                shutil.rmtree(tmp, ignore_errors=True)

    runner.run(suite, "cli_one_off_ticket_transfer", test_one_off_ticket_transfer)

    if remote and linux_bin is not None:
        _run_remote_cli_checks(runner, remote, linux_bin, keep_temp)
    elif remote is None:
        runner.run(
            suite,
            "cli_remote_cross_host_trust_and_send",
            lambda: (_ for _ in ()).throw(SkipTest("no --remote host specified")),
        )
