# fto-signal (Cloudflare Worker)

Lightweight TypeScript signaling-only server for `fto`, deployed at `https://signal.fto.pxr0.dev`.

- Uses SQLite-backed Durable Objects (`SignalHub`), sharded per session code (`session:<code>`) and per peer ID (`peer:<id>`).
- Uses Hibernatable WebSockets (`setWebSocketAutoResponse("ping", "pong")`) for instant session answer delivery, peer online presence, and connect-request pushes.
- Never relays file bytes, only small JSON session offers/answers, signed presence heartbeats, and connect-inbox messages with automatic alarm cleanup.

## Endpoints

- `GET /health`
- `POST / GET /sessions/{code}/offer`
- `POST / GET /sessions/{code}/answer`
- `GET /sessions/{code}/ws` (WebSocket push for session answer)
- `POST / GET /v1/presence`
- `POST /v1/connect/{peer_id}`
- `GET /v1/inbox/{peer_id}`
- `GET /v1/ws/{peer_id}` (authenticated WebSocket for peer presence & instant connect pushes)

## Push Wake-Up Secrets

UnifiedPush works out of the box with no secrets. To enable FCM HTTP v1 wake pings for Android `gms` builds, set `FCM_SERVICE_ACCOUNT_JSON` (or `FCM_PROJECT_ID`, `FCM_CLIENT_EMAIL`, and `FCM_PRIVATE_KEY`) as a Cloudflare Worker secret.

## Local Development

```bash
cd worker
npm install
npm run typecheck
npm run dev
```
