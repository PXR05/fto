import { DurableObject } from "cloudflare:workers";

const MAX_BODY_BYTES = 64 * 1024;
const SESSION_TTL_MS = 10 * 60 * 1000;
const PRESENCE_TTL_MS = 45 * 1000;
const CONNECT_TTL_MS = 60 * 1000;
const MAX_CLOCK_SKEW_SEC = 60;
const MAX_PRESENCE_IDS = 100;
const TICKET_VERSION = 2;

const encoder = new TextEncoder();

function normalizeCode(code) {
  return String(code || "").trim().toLowerCase();
}

function base64UrlToBytes(input) {
  if (typeof input !== "string" || input.length === 0) {
    throw new Error("invalid base64url");
  }
  const padded = input.replace(/-/g, "+").replace(/_/g, "/");
  const padLen = (4 - (padded.length % 4)) % 4;
  const bin = atob(padded + "=".repeat(padLen));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

async function verifyEd25519(pubB64Url, message, sigB64Url) {
  try {
    const pubBytes = base64UrlToBytes(pubB64Url);
    const sigBytes = base64UrlToBytes(sigB64Url);
    if (pubBytes.length !== 32 || sigBytes.length !== 64) {
      return false;
    }
    const key = await crypto.subtle.importKey(
      "raw",
      pubBytes,
      { name: "Ed25519" },
      false,
      ["verify"],
    );
    return await crypto.subtle.verify(
      { name: "Ed25519" },
      key,
      sigBytes,
      encoder.encode(message),
    );
  } catch {
    return false;
  }
}

function validateOffer(offer) {
  if (!offer || typeof offer !== "object") return "invalid offer";
  if (offer.v !== TICKET_VERSION) return `unsupported version ${offer.v}`;
  if (!offer.t || typeof offer.t !== "string") return "missing token";
  if (!offer.fp || typeof offer.fp !== "string") return "missing fingerprint";
  const hasDirect = Array.isArray(offer.d) && offer.d.length > 0;
  const hasICE = Boolean(offer.u) && Boolean(offer.p);
  if (!hasDirect && !hasICE) {
    return "offer must contain direct addresses or ICE credentials";
  }
  return null;
}

function validateAnswer(answer) {
  if (!answer || typeof answer !== "object") return "invalid answer";
  if (answer.v !== TICKET_VERSION) return `unsupported version ${answer.v}`;
  if (!answer.fp || typeof answer.fp !== "string") return "missing fingerprint";
  if (!answer.u || !answer.p) return "missing ICE credentials";
  return null;
}

async function readJSONLimited(request) {
  const lenHeader = request.headers.get("content-length");
  if (lenHeader && Number(lenHeader) > MAX_BODY_BYTES) {
    return { error: "payload too large", status: 413 };
  }
  const raw = await request.text();
  if (raw.length > MAX_BODY_BYTES) {
    return { error: "payload too large", status: 413 };
  }
  try {
    return { data: JSON.parse(raw) };
  } catch {
    return { error: "invalid json", status: 400 };
  }
}

function jsonResponse(data, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function textResponse(text, status = 200) {
  return new Response(text, {
    status,
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}

export class SignalHub extends DurableObject {
  constructor(ctx, env) {
    super(ctx, env);
    ctx.blockConcurrencyWhile(async () => {
      this.ctx.storage.sql.exec(`
        CREATE TABLE IF NOT EXISTS sessions (
          id INTEGER PRIMARY KEY CHECK (id = 1),
          offer_json TEXT,
          answer_json TEXT,
          expires_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS presence (
          id INTEGER PRIMARY KEY CHECK (id = 1),
          entry_json TEXT NOT NULL,
          expires_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS inbox (
          id INTEGER PRIMARY KEY AUTOINCREMENT,
          req_json TEXT NOT NULL,
          expires_at INTEGER NOT NULL
        );
      `);
    });
  }

  async scheduleAlarm(atMs) {
    const existing = await this.ctx.storage.getAlarm();
    if (existing === null || atMs < existing) {
      await this.ctx.storage.setAlarm(atMs);
    }
  }

  async alarm() {
    const now = Date.now();
    this.ctx.storage.sql.exec("DELETE FROM sessions WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM presence WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM inbox WHERE expires_at <= ?", now);

    const next = [];
    const s = this.ctx.storage.sql.exec("SELECT expires_at FROM sessions WHERE id = 1").toArray();
    if (s.length) next.push(s[0].expires_at);
    const p = this.ctx.storage.sql.exec("SELECT expires_at FROM presence WHERE id = 1").toArray();
    if (p.length) next.push(p[0].expires_at);
    const i = this.ctx.storage.sql.exec("SELECT MIN(expires_at) AS min_exp FROM inbox").toArray();
    if (i.length && i[0].min_exp != null) next.push(i[0].min_exp);
    if (next.length > 0) {
      await this.ctx.storage.setAlarm(Math.min(...next));
    }
  }

  async putOffer(offer) {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length > 0 && now < rows[0].expires_at) {
      return { status: 409, error: "session already exists" };
    }
    const expiresAt = now + SESSION_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT OR REPLACE INTO sessions (id, offer_json, answer_json, expires_at) VALUES (1, ?, NULL, ?)",
      JSON.stringify(offer),
      expiresAt,
    );
    await this.scheduleAlarm(expiresAt);
    return { status: 201 };
  }

  async getOffer() {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT offer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at || !rows[0].offer_json) {
      return null;
    }
    return JSON.parse(rows[0].offer_json);
  }

  async putAnswer(answer) {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT answer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at) {
      return { status: 404, error: "session not found" };
    }
    if (rows[0].answer_json) {
      return { status: 409, error: "answer already submitted" };
    }
    this.ctx.storage.sql.exec(
      "UPDATE sessions SET answer_json = ? WHERE id = 1",
      JSON.stringify(answer),
    );
    return { status: 201 };
  }

  async getAnswer() {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT answer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at || !rows[0].answer_json) {
      return null;
    }
    return JSON.parse(rows[0].answer_json);
  }

  async putPresence(entry) {
    const expiresAt = Date.now() + PRESENCE_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT OR REPLACE INTO presence (id, entry_json, expires_at) VALUES (1, ?, ?)",
      JSON.stringify(entry),
      expiresAt,
    );
    await this.scheduleAlarm(expiresAt);
  }

  async getPresence() {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT entry_json, expires_at FROM presence WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at) {
      return null;
    }
    return JSON.parse(rows[0].entry_json);
  }

  async enqueueConnect(req) {
    const expiresAt = Date.now() + CONNECT_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT INTO inbox (req_json, expires_at) VALUES (?, ?)",
      JSON.stringify(req),
      expiresAt,
    );
    await this.scheduleAlarm(expiresAt);
  }

  async drainInbox() {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec("SELECT req_json FROM inbox WHERE expires_at > ? ORDER BY id ASC", now)
      .toArray();
    this.ctx.storage.sql.exec("DELETE FROM inbox");
    return rows.map((r) => JSON.parse(r.req_json));
  }
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    const { pathname } = url;

    if (pathname === "/health") {
      return textResponse("ok\n", 200);
    }

    if (pathname.startsWith("/sessions/")) {
      const rest = pathname.slice("/sessions/".length);
      const parts = rest.split("/");
      if (parts.length !== 2 || !parts[0]) {
        return textResponse("invalid path\n", 400);
      }
      const code = normalizeCode(parts[0]);
      const kind = parts[1];
      const stub = env.SIGNAL_HUB.getByName(`session:${code}`);

      if (kind === "offer") {
        if (request.method === "POST") {
          const parsed = await readJSONLimited(request);
          if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
          const verr = validateOffer(parsed.data);
          if (verr) return textResponse(`${verr}\n`, 400);
          const res = await stub.putOffer(parsed.data);
          if (res.error) return textResponse(`${res.error}\n`, res.status);
          return new Response(null, { status: 201 });
        }
        if (request.method === "GET") {
          const offer = await stub.getOffer();
          if (!offer) return textResponse("session not found\n", 404);
          return jsonResponse(offer, 200);
        }
        return textResponse("method not allowed\n", 405);
      }

      if (kind === "answer") {
        if (request.method === "POST") {
          const parsed = await readJSONLimited(request);
          if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
          const verr = validateAnswer(parsed.data);
          if (verr) return textResponse(`${verr}\n`, 400);
          const res = await stub.putAnswer(parsed.data);
          if (res.error) return textResponse(`${res.error}\n`, res.status);
          return new Response(null, { status: 201 });
        }
        if (request.method === "GET") {
          const answer = await stub.getAnswer();
          if (!answer) return textResponse("answer not found\n", 404);
          return jsonResponse(answer, 200);
        }
        return textResponse("method not allowed\n", 405);
      }

      return textResponse("unknown resource\n", 404);
    }

    if (pathname === "/v1/presence") {
      if (request.method === "POST") {
        const parsed = await readJSONLimited(request);
        if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
        const entry = parsed.data;
        if (!entry?.peer_id || !entry?.fingerprint || !entry?.public_key || !entry?.signature) {
          return textResponse("missing peer fields\n", 400);
        }
        const nowSec = Math.floor(Date.now() / 1000);
        if (Math.abs(nowSec - Number(entry.timestamp)) > MAX_CLOCK_SKEW_SEC) {
          return textResponse("stale timestamp\n", 400);
        }
        const msg = `FTO-PRESENCE|${entry.peer_id}|${entry.fingerprint}|${entry.timestamp}`;
        const ok = await verifyEd25519(entry.public_key, msg, entry.signature);
        if (!ok) {
          return textResponse("invalid signature\n", 401);
        }
        const stub = env.SIGNAL_HUB.getByName(`peer:${entry.peer_id}`);
        await stub.putPresence(entry);
        return new Response(null, { status: 200 });
      }
      if (request.method === "GET") {
        const idsParam = (url.searchParams.get("ids") || "").trim();
        if (!idsParam) {
          return jsonResponse({ peers: [] }, 200);
        }
        const ids = [...new Set(idsParam.split(",").map((s) => s.trim()).filter(Boolean))].slice(0, MAX_PRESENCE_IDS);
        const results = await Promise.all(
          ids.map((id) => env.SIGNAL_HUB.getByName(`peer:${id}`).getPresence()),
        );
        return jsonResponse({ peers: results.filter(Boolean) }, 200);
      }
      return textResponse("method not allowed\n", 405);
    }

    if (pathname.startsWith("/v1/connect/")) {
      if (request.method !== "POST") {
        return textResponse("method not allowed\n", 405);
      }
      const targetID = decodeURIComponent(pathname.slice("/v1/connect/".length));
      if (!targetID || targetID.includes("/")) {
        return textResponse("invalid target peer id\n", 400);
      }
      const parsed = await readJSONLimited(request);
      if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
      const req = parsed.data;
      if (!req?.from_peer_id || !req?.offer) {
        return textResponse("missing from_peer_id or offer\n", 400);
      }
      const verr = validateOffer(req.offer);
      if (verr) return textResponse(`${verr}\n`, 400);
      const stub = env.SIGNAL_HUB.getByName(`peer:${targetID}`);
      await stub.enqueueConnect(req);
      return new Response(null, { status: 201 });
    }

    if (pathname.startsWith("/v1/inbox/")) {
      if (request.method !== "GET") {
        return textResponse("method not allowed\n", 405);
      }
      const peerID = decodeURIComponent(pathname.slice("/v1/inbox/".length));
      if (!peerID || peerID.includes("/")) {
        return textResponse("invalid peer id\n", 400);
      }
      const hdrPeer = request.headers.get("X-FTO-Peer-ID") || "";
      const hdrPub = request.headers.get("X-FTO-Public-Key") || "";
      const hdrTS = request.headers.get("X-FTO-Timestamp") || "";
      const hdrSig = request.headers.get("X-FTO-Signature") || "";
      if (hdrPeer !== peerID || !hdrPub || !hdrTS || !hdrSig) {
        return textResponse("unauthorized\n", 401);
      }
      const tsNum = Number(hdrTS);
      if (!Number.isFinite(tsNum)) {
        return textResponse("invalid timestamp\n", 400);
      }
      const nowSec = Math.floor(Date.now() / 1000);
      if (Math.abs(nowSec - tsNum) > MAX_CLOCK_SKEW_SEC) {
        return textResponse("stale timestamp\n", 401);
      }
      const ok = await verifyEd25519(hdrPub, `FTO-INBOX|${peerID}|${tsNum}`, hdrSig);
      if (!ok) {
        return textResponse("invalid signature\n", 401);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${peerID}`);
      const requests = await stub.drainInbox();
      return jsonResponse({ requests }, 200);
    }

    return textResponse("not found\n", 404);
  },
};
