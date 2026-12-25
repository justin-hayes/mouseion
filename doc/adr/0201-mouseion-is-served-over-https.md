# ADR 0201: Mouseion is served over HTTPS

Status: **Accepted; §3 amended by [ADR 0210](0210-cluster-deployment-contract.md)** · Date: 2026-12-18 · Author: Justin + OpenCode

Supersedes the TLS clause of [ADR 0009](0009-home-lab-auth-corpus-isolation.md)
§4 (plain HTTP over the tailnet) and settles its first open question. The
tailnet-only exposure and the rest of ADR 0009 are unchanged. Amends the
transport wording of [ADR 0143](0143-device-credentials-and-the-koreader-integration.md)
and [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md): Device and
Calibre library credentials now cross the tailnet inside TLS.

Decided in a grilling session on making Mouseion installable on a phone.

## Context

ADR 0009 let Mouseion serve plain HTTP because WireGuard already encrypts
traffic on the tailnet, and left open whether to enable HTTPS anyway. The
learner now wants to add Mouseion to a phone's home screen (the Installed app,
`doc/features/installed-app.md`). Browsers offer that only to a secure context,
which for anything but `localhost` means HTTPS. Plain HTTP now blocks a feature,
not just defence in depth.

Facts that shape the decision, as of 2026-12-18:

- The server has no TLS code. It listens on `MOUSEION_HTTP_ADDR` (`:8080`) and
  `compose.yaml` publishes `8080:8080` on the host.
- `MOUSEION_COOKIE_SECURE` sets `Secure` on the session and CSRF cookies; it
  defaults to false. The cookies are `HttpOnly`, `SameSite=Lax`, with no
  `__Host-` prefix.
- The Devices page builds the addresses it shows from the request, taking the
  scheme from `r.TLS`, so behind a TLS proxy it would show `http://`.
- Mouseion reads no `X-Forwarded-*` header.
- The KOReader plugin calls LuaSocket's `socket.http`, which hands an `https://`
  URL to the `ssl.https` (LuaSec) that KOReader bundles. KOReader verifies the
  peer against its bundled certifi CA file, which trusts Let's Encrypt. The
  Calibre plugin uses `urllib`, which verifies against the system store.
- Every asset the web app loads is served by Mouseion itself, and ADR 0199
  issues no presigned URLs, so HTTPS introduces no mixed content.

## Decision

### 1. HTTPS is required; plain HTTP is retired

Every client reaches Mouseion over HTTPS: browsers, the Installed app,
KOReader Devices and the Calibre plugin. There is no plain-HTTP listener on the
tailnet and no transition period: the learner and the few Devices move to the
`https://` address in one cutover. The tailnet stays the only way in
(ADR 0009 §4).

### 2. Mouseion does not terminate TLS

Mouseion keeps serving plain HTTP on `MOUSEION_HTTP_ADDR`, reachable only by
the TLS proxy in front of it. It holds no certificate, key or renewal logic, and
does not depend on which proxy terminates TLS. Anything that ends TLS and
forwards to `:8080` over a private network works.

### 3. The reference deployment is a `tailscale serve` sidecar

`compose.yaml` runs a Tailscale container that joins the tailnet as its own
machine, named `mouseion`, and serves
`https://mouseion.<tailnet>.ts.net` with `tailscale serve`, forwarding to the
web container. Tailscale obtains and renews the Let's Encrypt certificate.

- The sidecar needs an auth key (`TS_AUTHKEY`, in `.env`) and a state volume.
  The tailnet must have MagicDNS and HTTPS certificates enabled.
- The web container no longer publishes `8080` on the host; the sidecar is the
  only way in.
- Like every publicly trusted certificate, the `ts.net` certificate is recorded
  in public Certificate Transparency logs, which reveal the machine name
  `mouseion` and the tailnet's name. Neither grants access; this is accepted.

*Amended 2026-12-25 by [ADR 0210](0210-cluster-deployment-contract.md) §6:* the
sidecar is the Compose deployment. In a cluster, the platform's gateway ending
TLS in front of the web server is another valid TLS proxy under §2.

### 4. `MOUSEION_PUBLIC_URL` names the address Mouseion is reached at

A new setting, `MOUSEION_PUBLIC_URL` (for example
`https://mouseion.<tailnet>.ts.net`), replaces `MOUSEION_COOKIE_SECURE`.

- The addresses the Devices page shows (Mouseion's address for the Calibre
  plugin, the kosync address and the Reading feed address) are built from it,
  not from the request.
- Its scheme decides the transport-dependent behaviour in §5.
- Mouseion trusts no `X-Forwarded-*` header. One explicit setting cannot be
  spoofed by a request and suits a deployment with exactly one proxy.
- Unset, or `http://`, keeps today's behaviour for local development and the
  fixture server: addresses come from the request, and §5 does not apply.

### 5. HTTPS hardening follows the public URL's scheme

When `MOUSEION_PUBLIC_URL` is `https://`:

- The session and CSRF cookies are `Secure` and carry the `__Host-` prefix
  (`__Host-mouseion_session`), which pins them to this host and path `/`.
  Renaming them signs everyone out once.
- Every response carries `Strict-Transport-Security: max-age=31536000`, with no
  `includeSubDomains` and no preload. Once a browser has seen it, it can never
  reach this host over plain HTTP on any port, which §1 already requires.

When it is unset or `http://`, the cookies keep their plain names without
`Secure`, and no HSTS header is sent: WebKit has refused `Secure` cookies on
`http://127.0.0.1`, which the browser smoke tests use.

A Content-Security-Policy and other security headers are separate work.

### 6. Clients

- The KOReader plugin needs no TLS code: `socket.http` dispatches on the URL's
  scheme. Its address hint shows an `https://` example.
- The Calibre plugin needs no change; its address is updated to `https://`.

## Alternatives considered

- **Keep plain HTTP (ADR 0009).** Rejected: the Installed app needs a secure
  context.
- **Mouseion terminates TLS itself with `tailscale cert`.** Rejected: it puts
  certificate files and renewal into the server for no gain over a proxy that
  already does both.
- **Caddy, or another reverse proxy.** Not needed now. Caddy is worth revisiting
  when one of these comes up: a domain of the learner's own instead of
  `ts.net` (Caddy obtains certificates by DNS-01); several home-lab services
  that should share one entry point, headers, logs or a single sign-in layer;
  or access from outside the tailnet, which reopens ADR 0009 §4 in its own ADR
  whatever the proxy. Caddy can also take `ts.net` certificates from Tailscale,
  so moving to it need not leave the tailnet. Because of §2, the switch is a
  change to `compose.yaml` and not to Mouseion.
- **Trust `X-Forwarded-Proto` and `X-Forwarded-Host`.** Rejected in favour of
  §4: it is safe only while nothing but the proxy can reach `:8080`, and a
  mistake there lets a request choose the addresses Mouseion shows.
- **Keep plain HTTP for Device endpoints during a transition.** Rejected: HSTS
  covers the hostname on every port, so a browser could never use that
  listener, and two learners with a few Devices can move in one cutover.

## Consequences

- `compose.yaml`, `.env.example`, `README.md`, `SECURITY.md`,
  `doc/operations.md` and `doc/research/koreader-integration.md` describe the HTTPS address, the sidecar
  and `MOUSEION_PUBLIC_URL`; `MOUSEION_COOKIE_SECURE` is removed.
- Existing Devices and Calibre libraries are re-pointed at the `https://`
  address at the cutover; their credentials are unchanged.
- The Installed app (`doc/features/installed-app.md`) is unblocked.

## Related

- [ADR 0009](0009-home-lab-auth-corpus-isolation.md): tailnet-only exposure and
  sessions; its TLS clause is superseded here.
- [ADR 0143](0143-device-credentials-and-the-koreader-integration.md): Device
  credentials and KOReader.
- [ADR 0144](0144-push-from-calibre-and-serve-a-reading-feed.md): Calibre push
  and the Reading feed.
- [ADR 0199](0199-files-live-in-s3-compatible-object-storage.md): no presigned
  URLs, so no browser-facing store.
