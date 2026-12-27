# fto-signal (Cloudflare Worker)

Lightweight TypeScript signaling-only server for `fto`, deployed at `https://signal.fto.pxr0.dev`.

- Uses SQLite-backed Durable Objects (`SignalHub`), sharded per session code (`session:<code>`) and per peer ID (`peer:<id>`).
- Never relays file bytes, only small JSON session offers/answers, signed presence heartbeats, and connect-inbox messages with automatic alarm cleanup.

## Endpoints

- `GET /health`
- `POST / GET /sessions/{code}/offer`
- `POST / GET /sessions/{code}/answer`
- `POST / GET /v1/presence`
- `POST /v1/connect/{peer_id}`
- `GET /v1/inbox/{peer_id}`

## Local Development

```bash
cd worker
npm install
npm run typecheck
npm run dev
```
