import { DurableObject } from "cloudflare:workers";

export interface Env {
  SIGNAL_HUB: DurableObjectNamespace<SignalHub>;
  FCM_SERVICE_ACCOUNT_JSON?: string;
  FCM_PROJECT_ID?: string;
  FCM_CLIENT_EMAIL?: string;
  FCM_PRIVATE_KEY?: string;
}

interface FcmCredentials {
  projectId: string;
  clientEmail: string;
  privateKey: string;
}

const FCM_SCOPE = "https://www.googleapis.com/auth/firebase.messaging";
const OAUTH_TOKEN_URL = "https://oauth2.googleapis.com/token";
let cachedFcmToken: { token: string; expiresAt: number } | null = null;

function resolveFcmCredentials(env: Env): FcmCredentials | null {
  if (env.FCM_SERVICE_ACCOUNT_JSON) {
    try {
      const parsed = JSON.parse(env.FCM_SERVICE_ACCOUNT_JSON) as {
        project_id?: string;
        client_email?: string;
        private_key?: string;
      };
      if (parsed.project_id && parsed.client_email && parsed.private_key) {
        return {
          projectId: parsed.project_id.trim(),
          clientEmail: parsed.client_email.trim(),
          privateKey: parsed.private_key.replace(/\\n/g, "\n").trim(),
        };
      }
    } catch {
      return null;
    }
  }
  const projectId = (env.FCM_PROJECT_ID || "").trim();
  const clientEmail = (env.FCM_CLIENT_EMAIL || "").trim();
  const privateKey = (env.FCM_PRIVATE_KEY || "").replace(/\\n/g, "\n").trim();
  if (!projectId || !clientEmail || !privateKey) {
    return null;
  }
  return { projectId, clientEmail, privateKey };
}

function bytesToBase64Url(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

function pemToArrayBuffer(pem: string): ArrayBuffer {
  const body = pem
    .replace(/-----BEGIN [A-Z0-9 ]+-----/g, "")
    .replace(/-----END [A-Z0-9 ]+-----/g, "")
    .replace(/\s+/g, "");
  const binary = atob(body);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes.buffer;
}

async function getFcmAccessToken(creds: FcmCredentials): Promise<string | null> {
  const nowMs = Date.now();
  if (cachedFcmToken && cachedFcmToken.expiresAt - 60_000 > nowMs) {
    return cachedFcmToken.token;
  }
  const nowSec = Math.floor(nowMs / 1000);
  const enc = new TextEncoder();
  const header = bytesToBase64Url(enc.encode(JSON.stringify({ alg: "RS256", typ: "JWT" })));
  const claim = bytesToBase64Url(
    enc.encode(
      JSON.stringify({
        iss: creds.clientEmail,
        scope: FCM_SCOPE,
        aud: OAUTH_TOKEN_URL,
        iat: nowSec,
        exp: nowSec + 3600,
      }),
    ),
  );
  const signingInput = `${header}.${claim}`;
  const key = await crypto.subtle.importKey(
    "pkcs8",
    pemToArrayBuffer(creds.privateKey),
    { name: "RSASSA-PKCS1-v1_5", hash: "SHA-256" },
    false,
    ["sign"],
  );
  const sig = await crypto.subtle.sign(
    "RSASSA-PKCS1-v1_5",
    key,
    enc.encode(signingInput),
  );
  const assertion = `${signingInput}.${bytesToBase64Url(new Uint8Array(sig))}`;
  const resp = await fetch(OAUTH_TOKEN_URL, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({
      grant_type: "urn:ietf:params:oauth:grant-type:jwt-bearer",
      assertion,
    }),
  });
  if (!resp.ok) {
    console.warn(`wake: oauth token failed status=${resp.status}`);
    return null;
  }
  const data = (await resp.json()) as { access_token?: string; expires_in?: number };
  if (!data.access_token) {
    return null;
  }
  cachedFcmToken = {
    token: data.access_token,
    expiresAt: nowMs + (data.expires_in ?? 3600) * 1000,
  };
  return data.access_token;
}

async function sendFcmWakePing(
  creds: FcmCredentials,
  deviceToken: string,
): Promise<"ok" | "unregistered" | "error"> {
  const accessToken = await getFcmAccessToken(creds);
  if (!accessToken) {
    return "error";
  }
  const resp = await fetch(
    `https://fcm.googleapis.com/v1/projects/${encodeURIComponent(creds.projectId)}/messages:send`,
    {
      method: "POST",
      headers: {
        Authorization: `Bearer ${accessToken}`,
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        message: {
          token: deviceToken,
          data: { v: "1", t: "wake" },
          android: { priority: "HIGH", ttl: "60s" },
        },
      }),
    },
  );
  if (resp.ok) {
    return "ok";
  }
  if (resp.status === 404) {
    console.warn("wake: fcm endpoint 404 unregistered");
    return "unregistered";
  }
  try {
    const body = (await resp.json()) as {
      error?: { details?: Array<{ errorCode?: string }> };
    };
    const isUnregistered = body.error?.details?.some((d) => d.errorCode === "UNREGISTERED");
    if (isUnregistered) {
      console.warn("wake: fcm endpoint unregistered");
      return "unregistered";
    }
  } catch {}
  console.warn(`wake: fcm send failed status=${resp.status}`);
  return "error";
}

interface Offer {
  v: number;
  t: string;
  fp: string;
  d?: string[];
  u?: string;
  p?: string;
  c?: string[];
}

interface Answer {
  v: number;
  fp: string;
  u: string;
  p: string;
  c?: string[];
}

interface PresenceEntry {
  peer_id: string;
  name?: string;
  fingerprint: string;
  public_key: string;
  addrs?: string[];
  timestamp: number;
  signature: string;
}

interface ConnectRequest {
  from_peer_id: string;
  code?: string;
  offer: Offer;
}

interface TrustEvent {
  action: "trust_request" | "trust_accept" | "trust_decline" | "trust_revoke";
  from_peer_id: string;
  from_name?: string;
  from_public_key?: string;
  from_addrs?: string[];
  to_peer_id: string;
  timestamp: number;
  signature: string;
}

interface TrustEventRow extends Record<string, SqlStorageValue> {
  event_json: string;
}

interface PushEndpointRow extends Record<string, SqlStorageValue> {
  peer_id: string;
  provider: string;
  endpoint: string;
  updated_at: number;
}

interface PeerWSAttachment {
  kind: "peer";
  peer_id: string;
  name?: string;
  fingerprint: string;
  public_key: string;
  addrs?: string[];
  connected_at: number;
}

interface SessionRow extends Record<string, SqlStorageValue> {
  offer_json: string | null;
  answer_json: string | null;
  expires_at: number;
}

interface PresenceRow extends Record<string, SqlStorageValue> {
  entry_json: string;
  expires_at: number;
}

interface InboxRow extends Record<string, SqlStorageValue> {
  req_json: string;
}

interface MinExpRow extends Record<string, SqlStorageValue> {
  min_exp: number | null;
}

interface WebQueueRow extends Record<string, SqlStorageValue> {
  msg_json: string;
}

interface WebMetaRow extends Record<string, SqlStorageValue> {
  expires_at: number;
}

type ParseResult<T> =
  | { data: T; error?: undefined; status?: undefined }
  | { data?: undefined; error: string; status: number };

type MutationResult =
  | { status: number; error?: undefined }
  | { status: number; error: string };

const MAX_BODY_BYTES = 64 * 1024;
const SESSION_TTL_MS = 10 * 60 * 1000;
const PRESENCE_TTL_MS = 45 * 1000;
const CONNECT_TTL_MS = 60 * 1000;
const TRUST_EVENT_TTL_MS = 30 * 24 * 60 * 60 * 1000;
const PUSH_RATE_LIMIT_MS = 15 * 1000;
const MAX_CLOCK_SKEW_SEC = 60;
const MAX_PRESENCE_IDS = 100;
const TICKET_VERSION = 2;

function isPrivateOrLocalHost(hostname: string): boolean {
  const host = hostname.trim().toLowerCase().replace(/^\[|\]$/g, "");
  if (!host) return true;
  if (
    host === "localhost" ||
    host.endsWith(".localhost") ||
    host.endsWith(".local") ||
    host.endsWith(".internal")
  ) {
    return true;
  }
  const v4 = host.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (v4) {
    const a = Number(v4[1]);
    const b = Number(v4[2]);
    if (a === 0 || a === 10 || a === 127) return true;
    if (a === 169 && b === 254) return true;
    if (a === 172 && b >= 16 && b <= 31) return true;
    if (a === 192 && b === 168) return true;
    if (a === 100 && b >= 64 && b <= 127) return true;
    return false;
  }
  if (host.includes(":")) {
    if (
      host === "::" ||
      host === "::1" ||
      host.startsWith("fc") ||
      host.startsWith("fd") ||
      host.startsWith("fe80:") ||
      host.startsWith("::ffff:")
    ) {
      return true;
    }
  }
  return false;
}

function validatePushEndpoint(raw: string): string | null {
  if (typeof raw !== "string" || !raw.trim()) {
    return "missing push endpoint";
  }
  let parsed: URL;
  try {
    parsed = new URL(raw.trim());
  } catch {
    return "invalid push endpoint URL";
  }
  if (parsed.protocol !== "https:") {
    return "push endpoint must use https://";
  }
  if (isPrivateOrLocalHost(parsed.hostname)) {
    return "push endpoint host is not allowed";
  }
  return null;
}

const encoder = new TextEncoder();

function normalizeCode(code: string): string {
  return String(code || "").trim().toLowerCase();
}

function base64UrlToBytes(input: string): Uint8Array<ArrayBuffer> {
  if (typeof input !== "string" || input.length === 0) {
    throw new Error("invalid base64url");
  }
  const padded = input.replace(/-/g, "+").replace(/_/g, "/");
  const padLen = (4 - (padded.length % 4)) % 4;
  const bin = atob(padded + "=".repeat(padLen));
  const out = new Uint8Array(new ArrayBuffer(bin.length));
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

async function verifyEd25519(
  pubB64Url: string,
  message: string,
  sigB64Url: string,
): Promise<boolean> {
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

function validateOffer(offer: unknown): string | null {
  if (!offer || typeof offer !== "object") return "invalid offer";
  const o = offer as Partial<Offer>;
  if (o.v !== TICKET_VERSION) return `unsupported version ${String(o.v)}`;
  if (!o.t || typeof o.t !== "string") return "missing token";
  if (!o.fp || typeof o.fp !== "string") return "missing fingerprint";
  const hasDirect = Array.isArray(o.d) && o.d.length > 0;
  const hasICE = Boolean(o.u) && Boolean(o.p);
  if (!hasDirect && !hasICE) {
    return "offer must contain direct addresses or ICE credentials";
  }
  return null;
}

function validateAnswer(answer: unknown): string | null {
  if (!answer || typeof answer !== "object") return "invalid answer";
  const a = answer as Partial<Answer>;
  if (a.v !== TICKET_VERSION) return `unsupported version ${String(a.v)}`;
  if (!a.fp || typeof a.fp !== "string") return "missing fingerprint";
  if (!a.u || !a.p) return "missing ICE credentials";
  return null;
}

async function readJSONLimited<T>(request: Request): Promise<ParseResult<T>> {
  const lenHeader = request.headers.get("content-length");
  if (lenHeader && Number(lenHeader) > MAX_BODY_BYTES) {
    return { error: "payload too large", status: 413 };
  }
  const raw = await request.text();
  if (raw.length > MAX_BODY_BYTES) {
    return { error: "payload too large", status: 413 };
  }
  try {
    return { data: JSON.parse(raw) as T };
  } catch {
    return { error: "invalid json", status: 400 };
  }
}

function jsonResponse(data: unknown, status = 200): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function textResponse(text: string, status = 200): Response {
  return new Response(text, {
    status,
    headers: { "Content-Type": "text/plain; charset=utf-8" },
  });
}

async function verifyPeerAuthHeaders(
  request: Request,
  peerID: string,
): Promise<{ ok: true; publicKey: string } | { ok: false; status: number; error: string }> {
  const hdrPeer = request.headers.get("X-FTO-Peer-ID") || "";
  const hdrPub = request.headers.get("X-FTO-Public-Key") || "";
  const hdrTS = request.headers.get("X-FTO-Timestamp") || "";
  const hdrSig = request.headers.get("X-FTO-Signature") || "";
  if (hdrPeer !== peerID || !hdrPub || !hdrTS || !hdrSig) {
    return { ok: false, status: 401, error: "unauthorized" };
  }
  const tsNum = Number(hdrTS);
  if (!Number.isFinite(tsNum)) {
    return { ok: false, status: 400, error: "invalid timestamp" };
  }
  const nowSec = Math.floor(Date.now() / 1000);
  if (Math.abs(nowSec - tsNum) > MAX_CLOCK_SKEW_SEC) {
    return { ok: false, status: 401, error: "stale timestamp" };
  }
  const ok = await verifyEd25519(hdrPub, `FTO-INBOX|${peerID}|${tsNum}`, hdrSig);
  if (!ok) {
    return { ok: false, status: 401, error: "invalid signature" };
  }
  return { ok: true, publicKey: hdrPub };
}

export class SignalHub extends DurableObject<Env> {
  private lastWakeBySender = new Map<string, number>();

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.ctx.setWebSocketAutoResponse(
      new WebSocketRequestResponsePair("ping", "pong"),
    );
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
        CREATE TABLE IF NOT EXISTS trust_events (
          id INTEGER PRIMARY KEY AUTOINCREMENT,
          event_json TEXT NOT NULL,
          expires_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS push_endpoints (
          peer_id TEXT PRIMARY KEY,
          provider TEXT NOT NULL,
          endpoint TEXT NOT NULL,
          updated_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS web_meta (
          id INTEGER PRIMARY KEY CHECK (id = 1),
          expires_at INTEGER NOT NULL
        );
        CREATE TABLE IF NOT EXISTS web_queue (
          id INTEGER PRIMARY KEY AUTOINCREMENT,
          target_role TEXT NOT NULL,
          msg_json TEXT NOT NULL,
          expires_at INTEGER NOT NULL
        );
      `);
    });
  }

  async fetch(request: Request): Promise<Response> {
    if (request.headers.get("Upgrade")?.toLowerCase() !== "websocket") {
      return textResponse("expected websocket upgrade\n", 426);
    }

    const url = new URL(request.url);
    const { pathname } = url;

    if (pathname.startsWith("/sessions/") && pathname.endsWith("/ws")) {
      const now = Date.now();
      const rows = this.ctx.storage.sql
        .exec<SessionRow>("SELECT answer_json, expires_at FROM sessions WHERE id = 1")
        .toArray();
      if (rows.length === 0 || now >= rows[0].expires_at) {
        return textResponse("session not found\n", 404);
      }

      const pair = new WebSocketPair();
      const [client, server] = Object.values(pair);
      this.ctx.acceptWebSocket(server, ["answer"]);

      if (rows[0].answer_json) {
        try {
          server.send(rows[0].answer_json);
          server.close(1000, "answer delivered");
        } catch {
          try {
            server.close(1011, "send failed");
          } catch {}
        }
      }

      return new Response(null, { status: 101, webSocket: client });
    }

    if (pathname.startsWith("/v1/ws/")) {
      const peerID = decodeURIComponent(pathname.slice("/v1/ws/".length));
      if (!peerID || peerID.includes("/")) {
        return textResponse("invalid peer id\n", 400);
      }
      const publicKey = request.headers.get("X-FTO-Public-Key") || "";
      const fingerprint = request.headers.get("X-FTO-Fingerprint") || peerID;
      const name = request.headers.get("X-FTO-Device-Name") || "";
      const addrsHeader = request.headers.get("X-FTO-Addrs") || "";
      const addrs = addrsHeader
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);

      const pair = new WebSocketPair();
      const [client, server] = Object.values(pair);
      this.ctx.acceptWebSocket(server, ["peer"]);
      const attachment: PeerWSAttachment = {
        kind: "peer",
        peer_id: peerID,
        name: name || undefined,
        fingerprint,
        public_key: publicKey,
        addrs: addrs.length > 0 ? addrs : undefined,
        connected_at: Date.now(),
      };
      server.serializeAttachment(attachment);

      const now = Date.now();
      const rows = this.ctx.storage.sql
        .exec<InboxRow>("SELECT req_json FROM inbox WHERE expires_at > ? ORDER BY id ASC", now)
        .toArray();
      if (rows.length > 0) {
        this.ctx.storage.sql.exec("DELETE FROM inbox");
        for (const row of rows) {
          try {
            server.send(row.req_json);
          } catch {
            break;
          }
        }
      }

      return new Response(null, { status: 101, webSocket: client });
    }

    if (pathname.startsWith("/v1/web/")) {
      const role = (url.searchParams.get("role") || "").trim().toLowerCase();
      if (role !== "sender" && role !== "receiver") {
        return textResponse("invalid role\n", 400);
      }
      const tag = `web-${role}`;
      const existing = this.ctx.getWebSockets(tag);
      if (existing.length > 0) {
        return textResponse(`${role} already connected\n`, 409);
      }

      const now = Date.now();
      const expiresAt = now + SESSION_TTL_MS;
      this.ctx.storage.sql.exec(
        "INSERT OR REPLACE INTO web_meta (id, expires_at) VALUES (1, ?)",
        expiresAt,
      );
      await this.scheduleAlarm(expiresAt);

      const pair = new WebSocketPair();
      const [client, server] = Object.values(pair);
      this.ctx.acceptWebSocket(server, [tag]);

      const queued = this.ctx.storage.sql
        .exec<WebQueueRow>(
          "SELECT msg_json FROM web_queue WHERE target_role = ? AND expires_at > ? ORDER BY id ASC",
          role,
          now,
        )
        .toArray();
      if (queued.length > 0) {
        this.ctx.storage.sql.exec("DELETE FROM web_queue WHERE target_role = ?", role);
        for (const row of queued) {
          try {
            server.send(row.msg_json);
          } catch {
            break;
          }
        }
      }

      if (role === "receiver") {
        const joined = JSON.stringify({ type: "peer_joined" });
        for (const sws of this.ctx.getWebSockets("web-sender")) {
          try {
            sws.send(joined);
          } catch {}
        }
      } else if (this.ctx.getWebSockets("web-receiver").length > 0) {
        try {
          server.send(JSON.stringify({ type: "peer_joined" }));
        } catch {}
      }

      return new Response(null, { status: 101, webSocket: client });
    }

    return textResponse("not found\n", 404);
  }

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    if (message === "ping") {
      try {
        ws.send("pong");
      } catch {}
      return;
    }
    if (typeof message !== "string" || message.length > MAX_BODY_BYTES) {
      return;
    }
    const tags = this.ctx.getTags(ws);
    let targetRole: "sender" | "receiver" | null = null;
    if (tags.includes("web-sender")) {
      targetRole = "receiver";
    } else if (tags.includes("web-receiver")) {
      targetRole = "sender";
    }
    if (!targetRole) {
      return;
    }
    let parsed: { type?: string };
    try {
      parsed = JSON.parse(message) as { type?: string };
    } catch {
      return;
    }
    const allowed = new Set(["offer", "answer", "candidate", "bye"]);
    if (!parsed || typeof parsed.type !== "string" || !allowed.has(parsed.type)) {
      return;
    }
    const targetSockets = this.ctx.getWebSockets(`web-${targetRole}`);
    let delivered = false;
    for (const tws of targetSockets) {
      try {
        tws.send(message);
        delivered = true;
      } catch {}
    }
    if (!delivered) {
      const expiresAt = Date.now() + SESSION_TTL_MS;
      this.ctx.storage.sql.exec(
        "INSERT INTO web_queue (target_role, msg_json, expires_at) VALUES (?, ?, ?)",
        targetRole,
        message,
        expiresAt,
      );
      await this.scheduleAlarm(expiresAt);
    }
  }

  async webSocketClose(ws: WebSocket, code: number, reason: string): Promise<void> {
    try {
      ws.close(code, reason);
    } catch {}
  }

  async webSocketError(ws: WebSocket): Promise<void> {
    try {
      ws.close(1011, "error");
    } catch {}
  }

  private async scheduleAlarm(atMs: number): Promise<void> {
    const existing = await this.ctx.storage.getAlarm();
    if (existing === null || atMs < existing) {
      await this.ctx.storage.setAlarm(atMs);
    }
  }

  async alarm(): Promise<void> {
    const now = Date.now();
    this.ctx.storage.sql.exec("DELETE FROM sessions WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM presence WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM inbox WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM web_meta WHERE expires_at <= ?", now);
    this.ctx.storage.sql.exec("DELETE FROM web_queue WHERE expires_at <= ?", now);

    const next: number[] = [];
    const s = this.ctx.storage.sql
      .exec<SessionRow>("SELECT expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (s.length) {
      next.push(s[0].expires_at);
    } else {
      for (const ws of this.ctx.getWebSockets("answer")) {
        try {
          ws.close(1000, "session expired");
        } catch {}
      }
    }
    const p = this.ctx.storage.sql
      .exec<PresenceRow>("SELECT expires_at FROM presence WHERE id = 1")
      .toArray();
    if (p.length) next.push(p[0].expires_at);
    const i = this.ctx.storage.sql
      .exec<MinExpRow>("SELECT MIN(expires_at) AS min_exp FROM inbox")
      .toArray();
    if (i.length && i[0].min_exp != null) next.push(i[0].min_exp);
    const wm = this.ctx.storage.sql
      .exec<WebMetaRow>("SELECT expires_at FROM web_meta WHERE id = 1")
      .toArray();
    if (wm.length) {
      next.push(wm[0].expires_at);
    } else {
      for (const tag of ["web-sender", "web-receiver"]) {
        for (const ws of this.ctx.getWebSockets(tag)) {
          try {
            ws.close(1000, "session expired");
          } catch {}
        }
      }
    }
    if (next.length > 0) {
      await this.ctx.storage.setAlarm(Math.min(...next));
    }
  }

  async putOffer(offer: Offer): Promise<MutationResult> {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<SessionRow>("SELECT expires_at FROM sessions WHERE id = 1")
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

  async getOffer(): Promise<Offer | null> {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<SessionRow>("SELECT offer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at || !rows[0].offer_json) {
      return null;
    }
    return JSON.parse(rows[0].offer_json) as Offer;
  }

  async putAnswer(answer: Answer): Promise<MutationResult> {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<SessionRow>("SELECT answer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at) {
      return { status: 404, error: "session not found" };
    }
    if (rows[0].answer_json) {
      return { status: 409, error: "answer already submitted" };
    }
    const answerJSON = JSON.stringify(answer);
    this.ctx.storage.sql.exec(
      "UPDATE sessions SET answer_json = ? WHERE id = 1",
      answerJSON,
    );
    for (const ws of this.ctx.getWebSockets("answer")) {
      try {
        ws.send(answerJSON);
        ws.close(1000, "answer delivered");
      } catch {}
    }
    return { status: 201 };
  }

  async getAnswer(): Promise<Answer | null> {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<SessionRow>("SELECT answer_json, expires_at FROM sessions WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at || !rows[0].answer_json) {
      return null;
    }
    return JSON.parse(rows[0].answer_json) as Answer;
  }

  async putPresence(entry: PresenceEntry): Promise<void> {
    const expiresAt = Date.now() + PRESENCE_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT OR REPLACE INTO presence (id, entry_json, expires_at) VALUES (1, ?, ?)",
      JSON.stringify(entry),
      expiresAt,
    );
    await this.scheduleAlarm(expiresAt);
  }

  async getPresence(): Promise<PresenceEntry | null> {
    const sockets = this.ctx.getWebSockets("peer");
    if (sockets.length > 0) {
      let latest: PeerWSAttachment | null = null;
      for (const ws of sockets) {
        const att = ws.deserializeAttachment() as PeerWSAttachment | null;
        if (!att || att.kind !== "peer") continue;
        if (!latest || att.connected_at >= latest.connected_at) {
          latest = att;
        }
      }
      if (latest) {
        return {
          peer_id: latest.peer_id,
          name: latest.name,
          fingerprint: latest.fingerprint,
          public_key: latest.public_key,
          addrs: latest.addrs,
          timestamp: Math.floor(latest.connected_at / 1000),
          signature: "",
        };
      }
    }
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<PresenceRow>("SELECT entry_json, expires_at FROM presence WHERE id = 1")
      .toArray();
    if (rows.length === 0 || now >= rows[0].expires_at) {
      return null;
    }
    return JSON.parse(rows[0].entry_json) as PresenceEntry;
  }

  async enqueueTrustEvent(ev: TrustEvent): Promise<void> {
    const payload = JSON.stringify({ kind: "trust_event", trust_event: ev });
    let delivered = false;
    for (const ws of this.ctx.getWebSockets("peer")) {
      try {
        ws.send(payload);
        delivered = true;
      } catch {}
    }
    if (delivered) {
      return;
    }
    const expiresAt = Date.now() + TRUST_EVENT_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT INTO trust_events (event_json, expires_at) VALUES (?, ?)",
      JSON.stringify(ev),
      expiresAt,
    );
  }

  async drainTrustEvents(): Promise<TrustEvent[]> {
    const now = Date.now();
    this.ctx.storage.sql.exec("DELETE FROM trust_events WHERE expires_at <= ?", now);
    const rows = this.ctx.storage.sql
      .exec<TrustEventRow>("SELECT event_json FROM trust_events ORDER BY id ASC")
      .toArray();
    this.ctx.storage.sql.exec("DELETE FROM trust_events");
    const out: TrustEvent[] = [];
    for (const r of rows) {
      try {
        out.push(JSON.parse(r.event_json) as TrustEvent);
      } catch {}
    }
    return out;
  }

  async registerPushEndpoint(peerID: string, provider: string, endpoint: string): Promise<void> {
    this.ctx.storage.sql.exec(
      "INSERT OR REPLACE INTO push_endpoints (peer_id, provider, endpoint, updated_at) VALUES (?, ?, ?, ?)",
      peerID,
      provider,
      endpoint,
      Date.now(),
    );
  }

  async unregisterPushEndpoint(peerID: string): Promise<void> {
    this.ctx.storage.sql.exec("DELETE FROM push_endpoints WHERE peer_id = ?", peerID);
  }

  private async dispatchWakePing(senderPeerID: string): Promise<void> {
    const now = Date.now();
    const prev = this.lastWakeBySender.get(senderPeerID) || 0;
    if (now - prev < PUSH_RATE_LIMIT_MS) {
      return;
    }
    const rows = this.ctx.storage.sql
      .exec<PushEndpointRow>("SELECT peer_id, provider, endpoint, updated_at FROM push_endpoints LIMIT 1")
      .toArray();
    if (rows.length === 0) {
      console.log("wake: no push endpoint");
      return;
    }
    const row = rows[0];
    if (row.provider === "fcm") {
      const creds = resolveFcmCredentials(this.env);
      if (!creds) {
        console.warn("wake: missing fcm creds");
        return;
      }
      this.lastWakeBySender.set(senderPeerID, now);
      try {
        const result = await sendFcmWakePing(creds, row.endpoint);
        console.log(`wake: fcm result=${result}`);
        if (result === "unregistered") {
          this.ctx.storage.sql.exec("DELETE FROM push_endpoints WHERE peer_id = ?", row.peer_id);
        }
      } catch (err) {
        console.warn(`wake: fcm exception=${err instanceof Error ? err.name : "error"}`);
      }
      return;
    }
    if (row.provider !== "unifiedpush") {
      return;
    }
    if (validatePushEndpoint(row.endpoint) !== null) {
      return;
    }
    this.lastWakeBySender.set(senderPeerID, now);
    try {
      const upResp = await fetch(row.endpoint, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          TTL: "60",
          Urgency: "high",
        },
        body: JSON.stringify({ v: 1, t: "wake" }),
      });
      console.log(`wake: unifiedpush status=${upResp.status}`);
    } catch (err) {
      console.warn(`wake: unifiedpush exception=${err instanceof Error ? err.name : "error"}`);
    }
  }

  async enqueueConnect(req: ConnectRequest): Promise<void> {
    const payload = JSON.stringify(req);
    let delivered = false;
    for (const ws of this.ctx.getWebSockets("peer")) {
      try {
        ws.send(payload);
        delivered = true;
      } catch {}
    }
    if (delivered) {
      return;
    }
    const expiresAt = Date.now() + CONNECT_TTL_MS;
    this.ctx.storage.sql.exec(
      "INSERT INTO inbox (req_json, expires_at) VALUES (?, ?)",
      payload,
      expiresAt,
    );
    await this.scheduleAlarm(expiresAt);
    await this.dispatchWakePing(req.from_peer_id);
  }

  async drainInbox(): Promise<ConnectRequest[]> {
    const now = Date.now();
    const rows = this.ctx.storage.sql
      .exec<InboxRow>("SELECT req_json FROM inbox WHERE expires_at > ? ORDER BY id ASC", now)
      .toArray();
    this.ctx.storage.sql.exec("DELETE FROM inbox");
    return rows.map((r) => JSON.parse(r.req_json) as ConnectRequest);
  }
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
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
          const parsed = await readJSONLimited<Offer>(request);
          if (parsed.error !== undefined) return textResponse(`${parsed.error}\n`, parsed.status);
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
          const parsed = await readJSONLimited<Answer>(request);
          if (parsed.error !== undefined) return textResponse(`${parsed.error}\n`, parsed.status);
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

      if (kind === "ws") {
        if (request.method !== "GET") {
          return textResponse("method not allowed\n", 405);
        }
        return stub.fetch(request);
      }

      return textResponse("unknown resource\n", 404);
    }

    if (pathname === "/v1/presence") {
      if (request.method === "POST") {
        const parsed = await readJSONLimited<PresenceEntry>(request);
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
        const ids = [
          ...new Set(
            idsParam
              .split(",")
              .map((s) => s.trim())
              .filter(Boolean),
          ),
        ].slice(0, MAX_PRESENCE_IDS);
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
      const parsed = await readJSONLimited<ConnectRequest>(request);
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

    if (pathname.startsWith("/v1/web/")) {
      if (request.method !== "GET") {
        return textResponse("method not allowed\n", 405);
      }
      const code = normalizeCode(decodeURIComponent(pathname.slice("/v1/web/".length)));
      if (!code || code.includes("/")) {
        return textResponse("invalid session code\n", 400);
      }
      const stub = env.SIGNAL_HUB.getByName(`web:${code}`);
      return stub.fetch(request);
    }

    if (pathname.startsWith("/v1/ws/")) {
      if (request.method !== "GET") {
        return textResponse("method not allowed\n", 405);
      }
      const peerID = decodeURIComponent(pathname.slice("/v1/ws/".length));
      if (!peerID || peerID.includes("/")) {
        return textResponse("invalid peer id\n", 400);
      }
      const auth = await verifyPeerAuthHeaders(request, peerID);
      if (!auth.ok) {
        return textResponse(`${auth.error}\n`, auth.status);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${peerID}`);
      return stub.fetch(request);
    }

    if (pathname === "/v1/trust/send") {
      if (request.method !== "POST") {
        return textResponse("method not allowed\n", 405);
      }
      const parsed = await readJSONLimited<TrustEvent>(request);
      if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
      const ev = parsed.data;
      const validActions = new Set(["trust_request", "trust_accept", "trust_decline", "trust_revoke"]);
      if (!ev || !validActions.has(ev.action) || !ev.from_peer_id || !ev.to_peer_id || !ev.from_public_key || !ev.signature) {
        return textResponse("invalid trust event\n", 400);
      }
      const nowSec = Math.floor(Date.now() / 1000);
      if (Math.abs(nowSec - Number(ev.timestamp)) > MAX_CLOCK_SKEW_SEC * 5) {
        return textResponse("stale timestamp\n", 400);
      }
      const msg = `fto-trust-v1|${ev.action}|${ev.from_peer_id}|${ev.to_peer_id}|${ev.from_name || ""}|${ev.timestamp}`;
      const ok = await verifyEd25519(ev.from_public_key, msg, ev.signature);
      if (!ok) {
        return textResponse("invalid signature\n", 401);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${ev.to_peer_id}`);
      await stub.enqueueTrustEvent(ev);
      return new Response(null, { status: 201 });
    }

    if (pathname.startsWith("/v1/trust/inbox/")) {
      if (request.method !== "GET") {
        return textResponse("method not allowed\n", 405);
      }
      const peerID = decodeURIComponent(pathname.slice("/v1/trust/inbox/".length));
      if (!peerID || peerID.includes("/")) {
        return textResponse("invalid peer id\n", 400);
      }
      const auth = await verifyPeerAuthHeaders(request, peerID);
      if (!auth.ok) {
        return textResponse(`${auth.error}\n`, auth.status);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${peerID}`);
      const events = await stub.drainTrustEvents();
      return jsonResponse({ events }, 200);
    }

    if (pathname === "/v1/push/register") {
      const peerID = request.headers.get("X-FTO-Peer-ID") || "";
      if (!peerID || peerID.includes("/")) {
        return textResponse("unauthorized\n", 401);
      }
      const auth = await verifyPeerAuthHeaders(request, peerID);
      if (!auth.ok) {
        return textResponse(`${auth.error}\n`, auth.status);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${peerID}`);
      if (request.method === "POST") {
        const parsed = await readJSONLimited<{ provider?: string; endpoint?: string }>(request);
        if (parsed.error) return textResponse(`${parsed.error}\n`, parsed.status);
        const provider = String(parsed.data?.provider || "unifiedpush").trim().toLowerCase();
        if (provider !== "unifiedpush" && provider !== "fcm") {
          return textResponse("unsupported push provider\n", 400);
        }
        const endpoint = String(parsed.data?.endpoint || "").trim();
        if (provider === "unifiedpush") {
          const err = validatePushEndpoint(endpoint);
          if (err) return textResponse(`${err}\n`, 400);
        } else if (!endpoint) {
          return textResponse("missing push endpoint\n", 400);
        }
        await stub.registerPushEndpoint(peerID, provider, endpoint);
        return new Response(null, { status: 200 });
      }
      if (request.method === "DELETE") {
        await stub.unregisterPushEndpoint(peerID);
        return new Response(null, { status: 204 });
      }
      return textResponse("method not allowed\n", 405);
    }

    if (pathname.startsWith("/v1/inbox/")) {
      if (request.method !== "GET") {
        return textResponse("method not allowed\n", 405);
      }
      const peerID = decodeURIComponent(pathname.slice("/v1/inbox/".length));
      if (!peerID || peerID.includes("/")) {
        return textResponse("invalid peer id\n", 400);
      }
      const auth = await verifyPeerAuthHeaders(request, peerID);
      if (!auth.ok) {
        return textResponse(`${auth.error}\n`, auth.status);
      }
      const stub = env.SIGNAL_HUB.getByName(`peer:${peerID}`);
      const requests = await stub.drainInbox();
      return jsonResponse({ requests }, 200);
    }

    return textResponse("not found\n", 404);
  },
} satisfies ExportedHandler<Env>;
