import assert from "node:assert/strict";
import test from "node:test";

const BASE = (process.env.WORKER_URL || "").replace(/\/+$/, "");
if (!BASE) {
  throw new Error("WORKER_URL env var is required");
}

const enc = new TextEncoder();

function toB64Url(bytes) {
  return Buffer.from(bytes).toString("base64url");
}

async function generateIdentity() {
  const pair = await crypto.subtle.generateKey({ name: "Ed25519" }, true, ["sign", "verify"]);
  const rawPub = new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey));
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", rawPub));
  const peerId = toB64Url(digest.slice(0, 16));
  const pubB64 = toB64Url(rawPub);
  const sign = async (msg) => {
    const sig = new Uint8Array(await crypto.subtle.sign({ name: "Ed25519" }, pair.privateKey, enc.encode(msg)));
    return toB64Url(sig);
  };
  return { peerId, pubB64, sign };
}

async function authHeaders(id, ts = Math.floor(Date.now() / 1000)) {
  const sig = await id.sign(`FTO-INBOX|${id.peerId}|${ts}`);
  return {
    "X-FTO-Peer-ID": id.peerId,
    "X-FTO-Public-Key": id.pubB64,
    "X-FTO-Timestamp": String(ts),
    "X-FTO-Signature": sig,
  };
}

test("GET /health returns 200 ok", async () => {
  const res = await fetch(`${BASE}/health`);
  assert.equal(res.status, 200);
  const body = (await res.text()).trim();
  assert.equal(body, "ok");
});

test("POST/GET /v1/presence validates Ed25519 signature and timestamp", async () => {
  const alice = await generateIdentity();
  const ts = Math.floor(Date.now() / 1000);
  const validSig = await alice.sign(`FTO-PRESENCE|${alice.peerId}|${alice.peerId}|${ts}`);

  let res = await fetch(`${BASE}/v1/presence`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      peer_id: alice.peerId,
      name: "alice",
      fingerprint: alice.peerId,
      public_key: alice.pubB64,
      addrs: ["10.0.0.2:45872"],
      timestamp: ts,
      signature: validSig,
    }),
  });
  assert.equal(res.status, 200);

  res = await fetch(`${BASE}/v1/presence?ids=${encodeURIComponent(alice.peerId)}`);
  assert.equal(res.status, 200);
  const lookup = await res.json();
  assert.equal(lookup.peers.length, 1);
  assert.equal(lookup.peers[0].peer_id, alice.peerId);

  res = await fetch(`${BASE}/v1/presence`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      peer_id: alice.peerId,
      fingerprint: alice.peerId,
      public_key: alice.pubB64,
      timestamp: ts,
      signature: toB64Url(new Uint8Array(64)),
    }),
  });
  assert.equal(res.status, 401);

  const staleTs = ts - 300;
  const staleSig = await alice.sign(`FTO-PRESENCE|${alice.peerId}|${alice.peerId}|${staleTs}`);
  res = await fetch(`${BASE}/v1/presence`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      peer_id: alice.peerId,
      fingerprint: alice.peerId,
      public_key: alice.pubB64,
      timestamp: staleTs,
      signature: staleSig,
    }),
  });
  assert.equal(res.status, 400);
});

test("POST /v1/trust/send & GET /v1/trust/inbox/:peerID enforce auth and drain once", async () => {
  const alice = await generateIdentity();
  const bob = await generateIdentity();
  const ts = Math.floor(Date.now() / 1000);
  const msg = `fto-trust-v1|trust_request|${alice.peerId}|${bob.peerId}|alice|${ts}`;
  const sig = await alice.sign(msg);

  let res = await fetch(`${BASE}/v1/trust/send`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      action: "trust_bogus",
      from_peer_id: alice.peerId,
      from_name: "alice",
      from_public_key: alice.pubB64,
      to_peer_id: bob.peerId,
      timestamp: ts,
      signature: sig,
    }),
  });
  assert.equal(res.status, 400);

  res = await fetch(`${BASE}/v1/trust/send`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      action: "trust_request",
      from_peer_id: alice.peerId,
      from_name: "alice",
      from_public_key: alice.pubB64,
      to_peer_id: bob.peerId,
      timestamp: ts,
      signature: toB64Url(new Uint8Array(64)),
    }),
  });
  assert.equal(res.status, 401);

  res = await fetch(`${BASE}/v1/trust/send`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      action: "trust_request",
      from_peer_id: alice.peerId,
      from_name: "alice",
      from_public_key: alice.pubB64,
      from_addrs: ["10.0.0.12:45872"],
      to_peer_id: bob.peerId,
      timestamp: ts,
      signature: sig,
    }),
  });
  assert.equal(res.status, 201);

  res = await fetch(`${BASE}/v1/trust/inbox/${encodeURIComponent(bob.peerId)}`, {
    headers: await authHeaders(alice),
  });
  assert.equal(res.status, 401);

  res = await fetch(`${BASE}/v1/trust/inbox/${encodeURIComponent(bob.peerId)}`, {
    headers: await authHeaders(bob),
  });
  assert.equal(res.status, 200);
  const drained = await res.json();
  assert.equal(drained.events.length, 1);
  assert.equal(drained.events[0].action, "trust_request");
  assert.equal(drained.events[0].from_peer_id, alice.peerId);
  assert.deepEqual(drained.events[0].from_addrs, ["10.0.0.12:45872"]);

  res = await fetch(`${BASE}/v1/trust/inbox/${encodeURIComponent(bob.peerId)}`, {
    headers: await authHeaders(bob),
  });
  assert.equal(res.status, 200);
  const empty = await res.json();
  assert.equal(empty.events.length, 0);
});

test("POST/GET /sessions/:code/offer and answer lifecycle", async () => {
  const code = `e2e-${Date.now().toString(36)}`;
  const offer = { v: 2, t: "tok123", fp: "fp123", d: ["10.0.0.1:45872"] };
  const answer = { v: 2, fp: "fp456", u: "ufrag", p: "pwd123" };

  let res = await fetch(`${BASE}/sessions/${code}/offer`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(offer),
  });
  assert.equal(res.status, 201);

  res = await fetch(`${BASE}/sessions/${code}/offer`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(offer),
  });
  assert.equal(res.status, 409);

  res = await fetch(`${BASE}/sessions/${code}/offer`);
  assert.equal(res.status, 200);
  assert.deepEqual(await res.json(), offer);

  res = await fetch(`${BASE}/sessions/${code}/answer`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(answer),
  });
  assert.equal(res.status, 201);

  res = await fetch(`${BASE}/sessions/${code}/answer`);
  assert.equal(res.status, 200);
  assert.deepEqual(await res.json(), answer);
});

test("POST/DELETE /v1/push/register validates auth and blocks SSRF endpoints", async () => {
  const alice = await generateIdentity();
  const headers = await authHeaders(alice);

  let res = await fetch(`${BASE}/v1/push/register`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ provider: "unifiedpush", endpoint: "https://ntfy.sh/fto-test" }),
  });
  assert.equal(res.status, 401);

  for (const badUrl of [
    "http://ntfy.sh/fto-test",
    "https://127.0.0.1/hook",
    "https://10.0.0.1/hook",
    "https://192.168.1.1/hook",
    "https://169.254.169.254/latest/meta-data",
    "https://localhost/hook",
    "https://[::1]/hook",
  ]) {
    res = await fetch(`${BASE}/v1/push/register`, {
      method: "POST",
      headers: { ...headers, "Content-Type": "application/json" },
      body: JSON.stringify({ provider: "unifiedpush", endpoint: badUrl }),
    });
    assert.equal(res.status, 400, `expected 400 for ${badUrl}, got ${res.status}`);
  }

  res = await fetch(`${BASE}/v1/push/register`, {
    method: "POST",
    headers: { ...headers, "Content-Type": "application/json" },
    body: JSON.stringify({ provider: "unifiedpush", endpoint: "https://ntfy.sh/fto-e2e-test-topic" }),
  });
  assert.equal(res.status, 200);

  res = await fetch(`${BASE}/v1/push/register`, {
    method: "DELETE",
    headers: { "X-FTO-Peer-ID": alice.peerId },
  });
  assert.equal(res.status, 401);

  res = await fetch(`${BASE}/v1/push/register`, {
    method: "DELETE",
    headers,
  });
  assert.equal(res.status, 204);
});

test("WS /v1/web/:code relays SDP/ICE between sender and receiver and rejects duplicate roles", async () => {
  const wsBase = BASE.replace(/^http/, "ws");
  const code = `web-${Date.now().toString(36)}`;

  const openWS = (url) =>
    new Promise((resolve, reject) => {
      const ws = new WebSocket(url);
      ws.addEventListener("open", () => resolve(ws), { once: true });
      ws.addEventListener("error", (ev) => reject(ev.error || new Error("ws error")), { once: true });
    });

  const nextMsg = (ws, timeoutMs = 4000) =>
    new Promise((resolve, reject) => {
      const t = setTimeout(() => reject(new Error("ws message timeout")), timeoutMs);
      ws.addEventListener(
        "message",
        (ev) => {
          clearTimeout(t);
          resolve(JSON.parse(String(ev.data)));
        },
        { once: true },
      );
    });

  const sender = await openWS(`${wsBase}/v1/web/${code}?role=sender`);
  try {
    await assert.rejects(() => openWS(`${wsBase}/v1/web/${code}?role=sender`));

    const joinedPromise = nextMsg(sender);
    const receiver = await openWS(`${wsBase}/v1/web/${code}?role=receiver`);
    try {
      const joined = await joinedPromise;
      assert.equal(joined.type, "peer_joined");

      const offerPromise = nextMsg(receiver);
      sender.send(JSON.stringify({ type: "offer", sdp: "v=0-offer" }));
      assert.deepEqual(await offerPromise, { type: "offer", sdp: "v=0-offer" });

      const answerPromise = nextMsg(sender);
      receiver.send(JSON.stringify({ type: "answer", sdp: "v=0-answer" }));
      assert.deepEqual(await answerPromise, { type: "answer", sdp: "v=0-answer" });

      const candPromise = nextMsg(receiver);
      sender.send(JSON.stringify({ type: "candidate", candidate: { candidate: "cand:1" } }));
      assert.deepEqual(await candPromise, { type: "candidate", candidate: { candidate: "cand:1" } });
    } finally {
      receiver.close();
    }
  } finally {
    sender.close();
  }
});
