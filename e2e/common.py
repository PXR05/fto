from __future__ import annotations

import dataclasses
import hashlib
import http.client
import json
import os
import re
import shutil
import struct
import subprocess
import tempfile
import threading
import time
import xml.etree.ElementTree as ET
import zlib
from pathlib import Path
from typing import Any, Callable

REPO_ROOT = Path(__file__).resolve().parent.parent
FTO_EXE = REPO_ROOT / "fto.exe"
FTO_UI_EXE = REPO_ROOT / "fto-ui.exe"
ANDROID_DIR = REPO_ROOT / "android"
ANDROID_APK_FOSS = ANDROID_DIR / "app" / "build" / "outputs" / "apk" / "foss" / "debug" / "app-foss-universal-debug.apk"
ANDROID_APK = ANDROID_APK_FOSS if ANDROID_APK_FOSS.exists() else ANDROID_DIR / "app" / "build" / "outputs" / "apk" / "debug" / "app-universal-debug.apk"
ANDROID_PKG = "dev.pxr0.fto.debug"
ANDROID_MAIN_ACTIVITY = f"{ANDROID_PKG}/dev.pxr0.fto.MainActivity"
ANDROID_SHARE_ACTIVITY = f"{ANDROID_PKG}/dev.pxr0.fto.ShareActivity"

LOGCAT_NOISE_PATTERNS = (
    "Zygote",
    "MiuiPreloadClassImpl",
    "ashmem",
    "FramePredict",
    "FrameInsert",
    "FrameEvents",
    "avc:  denied",
    "ActivityThread: invoke error",
    "ProfileInstaller",
    "libEGL",
    "MIUIInput",
    "VibrateUtils",
    "InsetsSource",
    "miuiFreeFormStackInfo",
)


class SkipTest(Exception):
    pass


@dataclasses.dataclass
class TestResult:
    suite: str
    name: str
    status: str  # PASS | FAIL | SKIP
    duration_s: float
    detail: str = ""


class TestRunner:
    def __init__(self) -> None:
        self.results: list[TestResult] = []

    def run(self, suite: str, name: str, fn: Callable[[], str | None]) -> bool:
        t0 = time.monotonic()
        try:
            note = fn() or ""
            dur = time.monotonic() - t0
            self.results.append(TestResult(suite, name, "PASS", dur, note))
            suffix = f" ({note})" if note else ""
            print(f"[PASS] {suite}/{name} {dur:.2f}s{suffix}", flush=True)
            return True
        except SkipTest as exc:
            dur = time.monotonic() - t0
            self.results.append(TestResult(suite, name, "SKIP", dur, str(exc)))
            print(f"[SKIP] {suite}/{name} {dur:.2f}s ({exc})", flush=True)
            return True
        except Exception as exc:  # noqa: BLE001
            dur = time.monotonic() - t0
            msg = str(exc).strip().replace("\n", " | ")
            if len(msg) > 260:
                msg = msg[:257] + "..."
            self.results.append(TestResult(suite, name, "FAIL", dur, msg))
            print(f"[FAIL] {suite}/{name} {dur:.2f}s: {msg}", flush=True)
            return False

    def print_summary(self, total_s: float) -> None:
        passed = sum(1 for r in self.results if r.status == "PASS")
        failed = sum(1 for r in self.results if r.status == "FAIL")
        skipped = sum(1 for r in self.results if r.status == "SKIP")
        print("\n=== E2E Summary ===")
        print(f"{'Suite':<10} {'Test':<42} {'Status':<6} {'Time':>7}")
        print("-" * 70)
        for r in self.results:
            print(f"{r.suite:<10} {r.name:<42} {r.status:<6} {r.duration_s:>6.2f}s")
        print("-" * 70)
        print(f"Total: {len(self.results)} | PASS: {passed} | FAIL: {failed} | SKIP: {skipped} | Time: {total_s:.2f}s")

    def exit_code(self) -> int:
        return 1 if any(r.status == "FAIL" for r in self.results) else 0


def run_cmd(
    cmd: list[str] | str,
    *,
    cwd: Path | str | None = None,
    env: dict[str, str] | None = None,
    timeout: float = 60,
    input_bytes: bytes | None = None,
    check: bool = False,
) -> subprocess.CompletedProcess[bytes]:
    proc = subprocess.run(
        cmd,
        cwd=str(cwd) if cwd else None,
        env=env,
        input=input_bytes,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        timeout=timeout,
        shell=isinstance(cmd, str),
    )
    if check and proc.returncode != 0:
        out = (proc.stdout + b"\n" + proc.stderr).decode("utf-8", errors="replace").strip()
        raise AssertionError(f"command failed (rc={proc.returncode}): {cmd}\n{out}")
    return proc


def kill_process_tree(pid: int) -> None:
    if pid <= 0:
        return
    if os.name == "nt":
        subprocess.run(
            ["taskkill", "/F", "/T", "/PID", str(pid)],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=10,
        )
    else:
        try:
            os.kill(pid, 15)
        except OSError:
            pass


def stop_process(proc: subprocess.Popen[bytes] | None) -> None:
    if proc is None or proc.poll() is not None:
        return
    kill_process_tree(proc.pid)
    try:
        proc.wait(timeout=5)
    except subprocess.TimeoutExpired:
        proc.kill()


def sha256_bytes(data: bytes) -> str:
    return hashlib.sha256(data).hexdigest()


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def make_valid_png(width: int = 8, height: int = 8, rgb: tuple[int, int, int] = (255, 102, 51)) -> bytes:
    def chunk(ctype: bytes, data: bytes) -> bytes:
        crc = zlib.crc32(ctype + data) & 0xFFFFFFFF
        return struct.pack(">I", len(data)) + ctype + data + struct.pack(">I", crc)

    raw_rows = b"".join(b"\x00" + bytes(rgb) * width for _ in range(height))
    ihdr = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    return (
        b"\x89PNG\r\n\x1a\n"
        + chunk(b"IHDR", ihdr)
        + chunk(b"IDAT", zlib.compress(raw_rows))
        + chunk(b"IEND", b"")
    )


def wait_until(predicate: Callable[[], Any], timeout: float = 10.0, interval: float = 0.25) -> Any:
    deadline = time.monotonic() + timeout
    last_err: Exception | None = None
    while time.monotonic() < deadline:
        try:
            val = predicate()
            if val:
                return val
        except Exception as exc:  # noqa: BLE001
            last_err = exc
        time.sleep(interval)
    if last_err is not None:
        raise AssertionError(f"timed out after {timeout:.1f}s (last error: {last_err})")
    raise AssertionError(f"timed out after {timeout:.1f}s")


class TempDaemon:
    def __init__(
        self,
        name: str,
        listen_port: int,
        lan_port: int,
        *,
        fto_exe: Path = FTO_EXE,
        policy: str = "ask",
        no_signal: bool = True,
        enable_lan: bool = True,
        discoverable: bool = True,
        keep_temp: bool = False,
    ) -> None:
        self.name = name
        self.listen_port = listen_port
        self.lan_port = lan_port
        self.fto_exe = fto_exe
        self.policy = policy
        self.no_signal = no_signal
        self.enable_lan = enable_lan
        self.discoverable = discoverable
        self.keep_temp = keep_temp

        self.root: Path | None = None
        self.config_dir: Path | None = None
        self.output_dir: Path | None = None
        self.env: dict[str, str] = {}
        self.proc: subprocess.Popen[bytes] | None = None
        self.log_path: Path | None = None
        self._log_fh: Any = None

    def __enter__(self) -> "TempDaemon":
        self.root = Path(tempfile.mkdtemp(prefix=f"fto-e2e-{self.name}-"))
        self.config_dir = self.root / "config"
        self.output_dir = self.root / "output"
        self.config_dir.mkdir(parents=True, exist_ok=True)
        self.output_dir.mkdir(parents=True, exist_ok=True)

        cfg = {
            "device_name": self.name,
            "listen_port": self.listen_port,
            "lan_discovery_port": self.lan_port,
            "output_dir": str(self.output_dir),
            "policy": self.policy,
            "discoverable": self.discoverable,
            "enable_lan": self.enable_lan,
            "enable_nat_map": False,
            "enable_birthday_punch": True,
            "birthday_sockets": 64,
            "signal_url": "" if self.no_signal else "https://signal.fto.pxr0.dev",
        }
        (self.config_dir / "config.json").write_text(json.dumps(cfg, indent=2), encoding="utf-8")

        self.env = os.environ.copy()
        self.env["FTO_CONFIG_DIR"] = str(self.config_dir)
        self.env["APPDATA"] = str(self.root / "appdata")
        self.env["XDG_CONFIG_HOME"] = str(self.root / "xdg")

        cmd = [
            str(self.fto_exe),
            "daemon",
            "run",
            "-name",
            self.name,
            "-port",
            str(self.listen_port),
            "-output",
            str(self.output_dir),
            "-policy",
            self.policy,
            "-no-upnp",
        ]
        if self.no_signal:
            cmd.append("-no-signal")
        if not self.enable_lan:
            cmd.append("-no-lan")

        self.log_path = self.root / "daemon.log"
        self._log_fh = self.log_path.open("wb")
        self.proc = subprocess.Popen(
            cmd,
            env=self.env,
            stdout=self._log_fh,
            stderr=subprocess.STDOUT,
            cwd=str(REPO_ROOT),
        )

        def ready() -> bool:
            if self.proc and self.proc.poll() is not None:
                log_txt = self.log_path.read_text(encoding="utf-8", errors="replace") if self.log_path else ""
                raise RuntimeError(f"daemon {self.name} exited early (rc={self.proc.returncode}): {log_txt}")
            res = self.cli("daemon", "status", timeout=5)
            return res.returncode == 0 and b"running" in res.stdout.lower()

        wait_until(ready, timeout=10.0, interval=0.2)
        return self

    def __exit__(self, *_: Any) -> None:
        stop_process(self.proc)
        self.proc = None
        if self._log_fh is not None:
            try:
                self._log_fh.close()
            except (OSError, AttributeError, ValueError):
                pass
            self._log_fh = None
        if self.root is not None and not self.keep_temp:
            shutil.rmtree(self.root, ignore_errors=True)

    def cli(
        self,
        *args: str,
        input_bytes: bytes | None = None,
        timeout: float = 25,
        check: bool = False,
    ) -> subprocess.CompletedProcess[bytes]:
        return run_cmd(
            [str(self.fto_exe), *args],
            cwd=REPO_ROOT,
            env=self.env,
            timeout=timeout,
            input_bytes=input_bytes,
            check=check,
        )

    def peers_json(self) -> list[dict[str, Any]]:
        res = self.cli("peers", "--json", timeout=10, check=True)
        txt = res.stdout.decode("utf-8", errors="replace").strip()
        if not txt or txt == "null":
            return []
        return json.loads(txt)

    def saved_peers(self) -> list[dict[str, Any]]:
        assert self.config_dir is not None
        p = self.config_dir / "peers.json"
        if not p.exists():
            return []
        txt = p.read_text(encoding="utf-8", errors="replace").strip()
        if not txt or txt == "null":
            return []
        return json.loads(txt)

    def wait_for_peer(self, predicate: Callable[[dict[str, Any]], bool], timeout: float = 15.0) -> dict[str, Any]:
        def check() -> dict[str, Any] | None:
            for p in self.peers_json():
                if predicate(p):
                    return p
            return None

        return wait_until(check, timeout=timeout, interval=0.5)

    def peer_id(self) -> str:
        res = self.cli("pair", timeout=5, check=True)
        for line in res.stdout.decode("utf-8", errors="replace").splitlines():
            if line.startswith("Peer ID:"):
                return line.split(":", 1)[1].strip()
        return ""

    def ipc_info(self) -> dict[str, Any]:
        assert self.config_dir is not None
        raw = (self.config_dir / "ipc.json").read_text(encoding="utf-8")
        return json.loads(raw)

    def full_peer_id(self) -> str:
        info = self.ipc_info()
        conn = http.client.HTTPConnection(info["addr"], timeout=5)
        try:
            conn.request("GET", "/status", headers={"Authorization": f"Bearer {info['token']}"})
            resp = conn.getresponse()
            data = json.loads(resp.read().decode("utf-8"))
            assert resp.status == 200, f"/status returned {resp.status}: {data}"
            return str(data["peer_id"])
        finally:
            conn.close()

    def start_sse_listener(self) -> tuple[list[dict[str, Any]], Callable[[], None]]:
        info = self.ipc_info()
        events: list[dict[str, Any]] = []
        stop = threading.Event()
        conn_holder: list[http.client.HTTPConnection | None] = [None]
        ready = threading.Event()

        def worker() -> None:
            conn = http.client.HTTPConnection(info["addr"], timeout=30)
            conn_holder[0] = conn
            try:
                conn.request("GET", "/events", headers={"Authorization": f"Bearer {info['token']}"})
                resp = conn.getresponse()
                ready.set()
                while not stop.is_set():
                    line = resp.readline()
                    if not line:
                        break
                    text = line.decode("utf-8", errors="replace").strip()
                    if text.startswith("data:"):
                        payload = text[5:].strip()
                        try:
                            events.append(json.loads(payload))
                        except json.JSONDecodeError:
                            pass
            except (OSError, AttributeError, ValueError):
                pass
            finally:
                ready.set()
                try:
                    conn.close()
                except OSError:
                    pass

        t = threading.Thread(target=worker, daemon=True)
        t.start()
        ready.wait(timeout=3.0)

        def close() -> None:
            stop.set()
            c = conn_holder[0]
            if c is not None:
                try:
                    c.close()
                except OSError:
                    pass
            t.join(timeout=2.0)

        return events, close


@dataclasses.dataclass
class ParsedNotification:
    key: str
    pkg: str
    notif_id: int
    channel: str
    importance: int
    action_count: int
    title: str
    text: str
    actions: list[str]


class AdbClient:
    def __init__(self, serial: str | None = None) -> None:
        if not shutil.which("adb"):
            raise SkipTest("adb not found in PATH")
        self.serial = serial or self._detect_serial()

    @staticmethod
    def _detect_serial() -> str:
        res = run_cmd(["adb", "devices"], timeout=10, check=True)
        lines = res.stdout.decode("utf-8", errors="replace").splitlines()[1:]
        devices = [ln.split("\t")[0].strip() for ln in lines if "\tdevice" in ln]
        if not devices:
            raise SkipTest("no ADB device connected")
        if len(devices) > 1:
            raise SkipTest(f"multiple ADB devices connected ({', '.join(devices)}); pass --serial")
        return devices[0]

    def run(self, *args: str, timeout: float = 30, check: bool = False) -> subprocess.CompletedProcess[bytes]:
        return run_cmd(["adb", "-s", self.serial, *args], timeout=timeout, check=check)

    def shell(self, cmd: str, timeout: float = 30, check: bool = False) -> str:
        res = self.run("shell", cmd, timeout=timeout, check=check)
        return res.stdout.decode("utf-8", errors="replace")

    def run_as(self, cmd: str, pkg: str = ANDROID_PKG, timeout: float = 15, check: bool = False) -> str:
        return self.shell(f"run-as {pkg} {cmd}", timeout=timeout, check=check)

    def install(self, apk_path: Path, timeout: float = 120) -> None:
        self.run("install", "-r", str(apk_path), timeout=timeout, check=True)

    def pidof(self, pkg: str = ANDROID_PKG) -> str:
        return self.shell(f"pidof {pkg}").strip()

    def wake_screen(self) -> None:
        self.shell("input keyevent KEYCODE_WAKEUP")

    def dump_ui_xml(self) -> ET.Element:
        raw = self.shell(
            "uiautomator dump --compressed /sdcard/fto_e2e_ui.xml >/dev/null 2>&1 && cat /sdcard/fto_e2e_ui.xml",
            timeout=15,
        ).strip()
        if not raw.startswith("<?xml") and "<hierarchy" not in raw:
            raise RuntimeError(f"failed to dump UI XML (got {len(raw)} bytes)")
        start = raw.find("<hierarchy")
        if start > 0:
            raw = raw[start:]
        return ET.fromstring(raw)

    @staticmethod
    def find_node(
        root: ET.Element,
        *,
        text: str | None = None,
        text_contains: str | None = None,
        content_desc: str | None = None,
    ) -> ET.Element | None:
        for node in root.iter("node"):
            nt = node.attrib.get("text", "")
            nd = node.attrib.get("content-desc", "")
            if text is not None and nt != text:
                continue
            if text_contains is not None and text_contains.lower() not in nt.lower():
                continue
            if content_desc is not None and content_desc.lower() not in nd.lower():
                continue
            return node
        return None

    @staticmethod
    def list_texts(root: ET.Element) -> list[str]:
        return [n.attrib.get("text", "") for n in root.iter("node") if n.attrib.get("text", "")]

    def tap_bounds(self, bounds: str) -> None:
        m = re.match(r"\[(\d+),(\d+)\]\[(\d+),(\d+)\]", bounds)
        if not m:
            raise ValueError(f"invalid bounds: {bounds!r}")
        x = (int(m.group(1)) + int(m.group(3))) // 2
        y = (int(m.group(2)) + int(m.group(4))) // 2
        self.shell(f"input tap {x} {y}")

    def tap_text(
        self,
        text: str,
        *,
        timeout: float = 8.0,
        contains: bool = False,
        content_desc: bool = False,
    ) -> bool:
        deadline = time.monotonic() + timeout
        while time.monotonic() < deadline:
            try:
                root = self.dump_ui_xml()
            except Exception:
                time.sleep(0.4)
                continue
            if content_desc:
                node = self.find_node(root, content_desc=text)
            elif contains:
                node = self.find_node(root, text_contains=text)
            else:
                node = self.find_node(root, text=text)
            if node is not None and node.attrib.get("bounds"):
                self.tap_bounds(node.attrib["bounds"])
                return True
            time.sleep(0.5)
        return False

    def parse_notifications(self, pkg: str = ANDROID_PKG) -> list[ParsedNotification]:
        dump = self.shell(
            "dumpsys -t 5 notification --noredact | sed -n '/Notification List:/,/Notification listeners:/p'",
            timeout=10,
        )
        out: list[ParsedNotification] = []
        blocks = re.split(r"(?=    NotificationRecord\()", dump)
        for blk in blocks:
            hdr = re.match(
                r"    NotificationRecord\(0x[0-9a-f]+:\s+pkg=([^\s]+)\s+user=[^\s]+\s+id=(-?\d+).*?importance=(\d+)\s+key=([^\s]+).*?channel=([^\s\)]+).*?actions=(\d+)",
                blk,
                flags=re.DOTALL,
            )
            if not hdr:
                continue
            r_pkg, r_id, r_imp, r_key, r_chan, r_actions = hdr.groups()
            if r_pkg != pkg:
                continue
            title_m = re.search(r"android\.title=String\s+\((.*?)\)", blk)
            text_m = re.search(r"android\.text=String\s+\((.*?)\)", blk)
            actions = re.findall(r'Action\(title=([^,\)]+)', blk)
            if not actions:
                actions = re.findall(r"\[(\d+)\]\s+\"([^\"]+)\"\s+->", blk)
                actions = [a[1] for a in actions]
            out.append(
                ParsedNotification(
                    key=r_key,
                    pkg=r_pkg,
                    notif_id=int(r_id),
                    channel=r_chan,
                    importance=int(r_imp),
                    action_count=int(r_actions),
                    title=title_m.group(1) if title_m else "",
                    text=text_m.group(1) if text_m else "",
                    actions=actions,
                )
            )
        return out

    def clear_logcat(self) -> None:
        self.run("logcat", "-c", timeout=10)

    def audit_logcat(self, pkg: str = ANDROID_PKG) -> list[str]:
        res = self.run("logcat", "-d", "-v", "brief", timeout=20)
        lines = res.stdout.decode("utf-8", errors="replace").splitlines()
        pid = self.pidof(pkg)
        bad: list[str] = []
        for ln in lines:
            if any(noise in ln for noise in LOGCAT_NOISE_PATTERNS):
                continue
            if "FATAL EXCEPTION" in ln or "AndroidRuntime" in ln:
                if pkg in ln or (pid and f"({pid})" in ln) or "FATAL EXCEPTION" in ln:
                    bad.append(ln)
                continue
            if ln.startswith("E/") and (
                "FtoRepository" in ln
                or "FtoTransferService" in ln
                or "GoLog" in ln
                or (pid and f"({pid})" in ln)
            ):
                bad.append(ln)
        return bad
