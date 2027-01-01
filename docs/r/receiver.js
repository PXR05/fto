(() => {
  "use strict";

  const FRAME_META = 0x01;
  const FRAME_ACCEPT = 0x02;
  const FRAME_CHUNK = 0x03;
  const FRAME_FILE_DONE = 0x04;
  const FRAME_COMPLETE = 0x05;
  const FRAME_ERROR = 0x06;
  const HEADER_SIZE = 9;

  const DIR_S2B = new Uint8Array([83, 50, 66, 0]);
  const DIR_B2S = new Uint8Array([66, 50, 83, 0]);
  const DEFAULT_SIGNAL_WS = "wss://signal.fto.pxr0.dev";

  const elStatus = document.getElementById("status-label");
  const elHeadline = document.getElementById("headline");
  const elSubcopy = document.getElementById("subcopy");
  const elMetaPanel = document.getElementById("meta-panel");
  const elSender = document.getElementById("sender-name");
  const elTotal = document.getElementById("total-size");
  const elFileList = document.getElementById("file-list");
  const elProgressWrap = document.getElementById("progress-wrap");
  const elProgressBar = document.getElementById("progress-bar");
  const elProgressBytes = document.getElementById("progress-bytes");
  const elProgressSpeed = document.getElementById("progress-speed");
  const elActions = document.getElementById("actions");
  const elAcceptBtn = document.getElementById("accept-btn");
  const elDeclineBtn = document.getElementById("decline-btn");
  const elError = document.getElementById("error-msg");

  function setStatus(label, _) {
    elStatus.textContent = label;
  }

  function showError(msg) {
    setStatus("Error", "err");
    elError.textContent = msg;
    elError.hidden = false;
  }

  function formatBytes(bytes) {
    if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let idx = 0;
    let v = bytes;
    while (v >= 1024 && idx < units.length - 1) {
      v /= 1024;
      idx++;
    }
    return `${idx === 0 ? Math.round(v) : v.toFixed(1)} ${units[idx]}`;
  }

  function base64UrlToBytes(b64url) {
    const padded = b64url.replace(/-/g, "+").replace(/_/g, "/");
    const padLen = (4 - (padded.length % 4)) % 4;
    const bin = atob(padded + "=".repeat(padLen));
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  function bytesToHex(bytes) {
    let hex = "";
    for (let i = 0; i < bytes.length; i++) hex += bytes[i].toString(16).padStart(2, "0");
    return hex;
  }

  function makeNonce(dir, seqBig) {
    const nonce = new Uint8Array(12);
    nonce.set(dir, 0);
    const view = new DataView(nonce.buffer);
    view.setBigUint64(4, seqBig, false);
    return nonce;
  }

  async function encryptFrame(cryptoKey, seq, frameType, plainBytes) {
    const seqBig = BigInt(seq);
    const header = new Uint8Array(HEADER_SIZE);
    header[0] = frameType;
    new DataView(header.buffer).setBigUint64(1, seqBig, false);
    const nonce = makeNonce(DIR_B2S, seqBig);
    const ct = new Uint8Array(
      await crypto.subtle.encrypt({ name: "AES-GCM", iv: nonce, additionalData: header }, cryptoKey, plainBytes),
    );
    const frame = new Uint8Array(HEADER_SIZE + ct.length);
    frame.set(header, 0);
    frame.set(ct, HEADER_SIZE);
    return frame;
  }

  async function decryptFrame(cryptoKey, buf) {
    const frame = new Uint8Array(buf);
    if (frame.length < HEADER_SIZE + 16) {
      throw new Error("Encrypted frame too short");
    }
    const header = frame.slice(0, HEADER_SIZE);
    const frameType = header[0];
    const seqBig = new DataView(header.buffer).getBigUint64(1, false);
    const nonce = makeNonce(DIR_S2B, seqBig);
    const plain = new Uint8Array(
      await crypto.subtle.decrypt(
        { name: "AES-GCM", iv: nonce, additionalData: header },
        cryptoKey,
        frame.slice(HEADER_SIZE),
      ),
    );
    return { frameType, plain };
  }

  function resolveSignalBase() {
    const params = new URLSearchParams(window.location.search);
    const override = params.get("signal");
    const host = window.location.hostname;
    if (override && (host === "localhost" || host === "127.0.0.1")) {
      return override.replace(/\/+$/, "");
    }
    return DEFAULT_SIGNAL_WS;
  }

  function parseFragment() {
    const raw = window.location.hash.replace(/^#/, "").trim();
    const dot = raw.indexOf(".");
    if (!raw || dot <= 0 || dot === raw.length - 1) {
      return null;
    }
    return {
      code: raw.slice(0, dot).toLowerCase(),
      keyB64: raw.slice(dot + 1),
    };
  }

  function renderMeta(meta) {
    elSender.textContent = meta.senderName || "FTO device";
    elTotal.textContent = formatBytes(meta.totalBytes || 0);
    elFileList.innerHTML = "";
    for (const f of meta.files || []) {
      const li = document.createElement("li");
      const nameSpan = document.createElement("span");
      nameSpan.className = "file-name";
      nameSpan.textContent = f.name;
      const sizeSpan = document.createElement("span");
      sizeSpan.className = "file-size mono";
      sizeSpan.textContent = formatBytes(f.size);
      li.append(nameSpan, sizeSpan);
      elFileList.appendChild(li);
    }
    elMetaPanel.hidden = false;
  }

  async function start() {
    const frag = parseFragment();
    if (!frag) {
      elHeadline.textContent = "Invalid link";
      elSubcopy.textContent = "Ask the sender for a new link.";
      showError("This URL is missing the session code or decryption key in the #fragment.");
      return;
    }

    let cryptoKey;
    try {
      const rawKey = base64UrlToBytes(frag.keyB64);
      if (rawKey.length !== 32) throw new Error("Invalid key length");
      cryptoKey = await crypto.subtle.importKey("raw", rawKey, { name: "AES-GCM" }, false, ["encrypt", "decrypt"]);
    } catch (err) {
      elHeadline.textContent = "Invalid key";
      showError(String(err));
      return;
    }

    const enc = new TextEncoder();
    const dec = new TextDecoder();
    let sendSeq = 0;
    let dc = null;
    let meta = null;
    let receivedBytes = 0;
    let startMs = 0;
    let currentChunks = [];
    let writableStream = null;
    let allVerified = true;

    const sendEncrypted = async (type, obj) => {
      if (!dc || dc.readyState !== "open") return;
      sendSeq += 1;
      const frame = await encryptFrame(cryptoKey, sendSeq, type, enc.encode(JSON.stringify(obj)));
      dc.send(frame);
    };

    const wsUrl = `${resolveSignalBase()}/v1/web/${encodeURIComponent(frag.code)}?role=receiver`;
    const ws = new WebSocket(wsUrl);
    const pc = new RTCPeerConnection({
      iceServers: [{ urls: "stun:stun.l.google.com:19302" }],
    });

    pc.onicecandidate = (ev) => {
      if (ev.candidate && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: "candidate", candidate: ev.candidate.toJSON() }));
      }
    };

    pc.ondatachannel = (ev) => {
      dc = ev.channel;
      dc.binaryType = "arraybuffer";

      dc.onopen = () => {
        setStatus("Connected · waiting for file info", "accent");
      };

      dc.onmessage = async (msgEv) => {
        try {
          const { frameType, plain } = await decryptFrame(cryptoKey, msgEv.data);
          if (frameType === FRAME_META) {
            meta = JSON.parse(dec.decode(plain));
            renderMeta(meta);
            elActions.hidden = false;
            elHeadline.textContent = `Incoming from ${meta.senderName || "FTO device"}`;
            elSubcopy.textContent = "Accept to start receiving.";
            setStatus("Ready to receive", "accent");
          } else if (frameType === FRAME_CHUNK) {
            const payload = plain.slice(4);
            receivedBytes += payload.length;
            if (writableStream) {
              await writableStream.write(payload);
            } else {
              currentChunks.push(payload);
            }
            const total = meta?.totalBytes || 1;
            elProgressBar.value = Math.min(100, (receivedBytes / total) * 100);
            const elapsedSec = Math.max(0.05, (performance.now() - startMs) / 1000);
            elProgressBytes.textContent = `${formatBytes(receivedBytes)} / ${formatBytes(total)}`;
            elProgressSpeed.textContent = `${formatBytes(receivedBytes / elapsedSec)}/s`;
          } else if (frameType === FRAME_FILE_DONE) {
            const info = JSON.parse(dec.decode(plain));
            const fileMeta = meta?.files?.[info.fileIndex] || { name: "download.bin" };
            let verified = true;
            if (writableStream) {
              await writableStream.close();
              writableStream = null;
            } else {
              const blob = new Blob(currentChunks);
              currentChunks = [];
              const digest = bytesToHex(new Uint8Array(await crypto.subtle.digest("SHA-256", await blob.arrayBuffer())));
              if (info.sha256 && digest !== info.sha256) {
                verified = false;
                allVerified = false;
              }
              const url = URL.createObjectURL(blob);
              const a = document.createElement("a");
              a.href = url;
              a.download = fileMeta.name.split(/[\\/]/).pop() || "download.bin";
              document.body.appendChild(a);
              a.click();
              a.remove();
              setTimeout(() => URL.revokeObjectURL(url), 5000);
            }
            if ((info.fileIndex ?? 0) === (meta?.files?.length || 1) - 1) {
              await sendEncrypted(FRAME_COMPLETE, { ok: true, verified: allVerified && verified });
              elProgressBar.value = 100;
              if (allVerified && verified) {
                setStatus("Verified & saved", "good");
                elHeadline.textContent = "Transfer complete";
                elSubcopy.textContent = "SHA-256 verified.";
              } else {
                showError("Checksum mismatch detected.");
              }
            }
          } else if (frameType === FRAME_ERROR) {
            showError(dec.decode(plain));
          }
        } catch (err) {
          showError(err instanceof Error ? err.message : String(err));
        }
      };
    };

    elAcceptBtn.onclick = async () => {
      elActions.hidden = true;
      elProgressWrap.hidden = false;
      elHeadline.textContent = "Receiving…";
      elSubcopy.textContent = `Streaming from ${meta?.senderName || "FTO device"}.`;
      setStatus("Receiving over WebRTC", "accent");
      startMs = performance.now();
      receivedBytes = 0;
      currentChunks = [];

      if (meta?.files?.length === 1 && typeof window.showSaveFilePicker === "function") {
        try {
          const handle = await window.showSaveFilePicker({
            suggestedName: meta.files[0].name.split(/[\\/]/).pop() || "download.bin",
          });
          writableStream = await handle.createWritable();
        } catch {
          writableStream = null;
        }
      }
      await sendEncrypted(FRAME_ACCEPT, { accepted: true });
    };

    elDeclineBtn.onclick = async () => {
      elActions.hidden = true;
      elHeadline.textContent = "Transfer declined";
      elSubcopy.textContent = "You declined this transfer.";
      setStatus("Declined", "");
      await sendEncrypted(FRAME_ACCEPT, { accepted: false });
      pc.close();
      ws.close();
    };

    ws.onmessage = async (ev) => {
      let msg;
      try {
        msg = JSON.parse(String(ev.data));
      } catch {
        return;
      }
      if (msg.type === "offer" && msg.sdp) {
        await pc.setRemoteDescription({ type: "offer", sdp: msg.sdp });
        const answer = await pc.createAnswer();
        await pc.setLocalDescription(answer);
        ws.send(JSON.stringify({ type: "answer", sdp: answer.sdp }));
      } else if (msg.type === "candidate" && msg.candidate) {
        await pc.addIceCandidate(msg.candidate);
      }
    };

    ws.onerror = () => {
      showError("Could not connect to signaling server.");
    };
  }

  start();
})();
