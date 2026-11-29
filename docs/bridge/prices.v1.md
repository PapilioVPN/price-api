# Asset prices — version 1

Price-API publishes each successfully stored **final asset price**. Derived assets
use the same contract. Raw provider quotes, bubbles and failed calculation attempts
are not sent. Publication follows each successful calculation, including an unchanged price.

## Transport

- SDK: the pinned `github.com/PapilioVPN/go-bridge` module; JSON over NATS JetStream, readable by `py-bridge`.
- Subject: `bridge.subject` in `config.yml`; example `pricing.assets.prices.v1`.
- Stream: `bridge.stream`; example `PRICING`. Provision the stream with the subject
  before enabling the integration. Price-API does not change broker topology.
- One message represents one asset. Batch calculations insert their messages with
  one native outbox batch; they do not introduce a second payload shape.
- Headers: `content-type: application/json`, `event_id`, and `Nats-Msg-Id` equal to
  `event_id`. That identity is stable for redelivery of one stored outbox message.

## Payload

```json
{
  "code": "gold18",
  "price": 108500000,
  "buy_price": 108000000,
  "sell_price": 109000000,
  "fee": null,
  "currency": "rial",
  "calculated_at": "2026-11-21T08:30:00Z"
}
```

| Field | JSON type | Meaning |
| --- | --- | --- |
| `code` | string | Exact asset code; use this to match Core's asset. |
| `price` | integer or null | Final reference price. |
| `buy_price` | integer or null | Our purchase price. |
| `sell_price` | integer or null | Our sale price. |
| `fee` | integer or null | Monetary fee, including its sign. |
| `currency` | string | `rial`: amounts in rials; `usd`: amounts in US cents. |
| `calculated_at` | RFC 3339 string | UTC calculation time; fractional seconds may be present. |

All amount keys are present. `null` means unavailable; zero is a real value.
No field substitutes for another. A successful buy/sell-only result can have
`price: null`. Amounts are signed 64-bit integers, never floating-point numbers.
Python consumers should use `int | None`. JavaScript consumers must account for
integers above `Number.MAX_SAFE_INTEGER`; the contract permits the entire int64 range.
The payload is the JSON object itself, without an HTTP response envelope or
Watermill's internal SQL envelope. Consumers should tolerate additional fields;
incompatible meanings or units require a new contract version/subject.

## Delivery and subscriber handling

1. Price-API stores the final price in Redis, then commits a PostgreSQL outbox
   message. These are separate writes. A failure between them can leave a saved
   price without a message; this integration does not provide cross-store atomicity.
2. Bridge's relay forwards pending messages and deletes them after JetStream's
   storage acknowledgment. Broker failure leaves them pending for native retry.
   This acknowledgment does not mean Core has processed the message.
3. Core uses an independent durable JetStream consumer. Replicas processing the
   same subscription share that consumer; other applications use their own durable.
4. Apply the price successfully before ACK; failed processing must remain eligible
   for redelivery. Deduplicate by `event_id`. Delivery is at least once.
5. Match by `code` and apply only a newer `calculated_at` than the stored snapshot.
   For an equal timestamp retain the existing snapshot. There is no global ordering
   promise across workers or assets. A repeated calculation can create a new event ID.

When a calculation fails or has no available price, Price-API keeps the previous
successful cached price and publishes no replacement. Disabling Bridge stops new
outbox writes and the relay; previously pending messages remain for re-enablement.
Enabling Bridge starts forwarding new calculations and pending messages, without
automatically replaying every existing Redis price. Dropping the outbox table
during a migration rollback deletes pending messages.

## Browser WebSocket feeds

Both endpoints are send-only and emit a JSON object per successful final-price
update, including derived prices. They work independently of `bridge.enabled`.
The public/private distinction is enforced on the server:

| Path | Access | Message |
| --- | --- | --- |
| `/assets/prices/ws` | Public | Only `code` and integer `price`; active, nonhidden assets with a reference price. |
| `/admin/assets/prices/ws` | Core JWT with pricing READ | The full cached-price representation, identical to `GET /admin/assets/codes/{code}/price`'s `data`, including buy/sell/fee, currency and calculation details. |

Public example:

```json
{"code":"gold18","price":108500000}
```

Frames contain the payload directly, without an HTTP envelope. Private fields
retain explicit nulls, zeros and int64 values. A private connection closes when
its JWT expires. Non-browser clients can supply `Authorization: Bearer <token>`
in the upgrade request. Browsers offer the JWT as a separate subprotocol:

```javascript
const publicPrices = new WebSocket("wss://prices.example/assets/prices/ws");
const privatePrices = new WebSocket(
  "wss://prices.example/admin/assets/prices/ws",
  ["prices.v1", `bearer.${accessToken}`],
);
```

Only `prices.v1` is negotiated; the JWT is never echoed as the selected protocol.
Tokens are not accepted from URL query parameters. Use TLS and avoid logging
authorization/protocol request headers. Clients do not send application messages;
native WebSocket ping/pong and close frames are supported.

`websocket` in `config.yml` controls enablement, the Redis Pub/Sub channel, allowed frontend origin host
patterns, the per-process connection cap and I/O bounds. Empty origin patterns
retain native same-host admission; add the frontend host explicitly for a separate
origin. Public and private connections share the cap. Each open socket owns one
native Redis Pub/Sub subscription, released on disconnect; no database query or
price calculation runs per connected client or per socket message.

This is a live feed, not durable replay. Initial state and recovery after reconnect
come from the existing HTTP price APIs. Subscription setup and reconnects can miss
updates; slow clients have bounded buffering and writes. Unlike Bridge delivery,
these notifications do not use the PostgreSQL outbox. Successful calculations emit
again even when the numerical price is unchanged; failed attempts emit nothing.
