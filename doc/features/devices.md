# Devices

Status: **Implemented (adding, listing, KOReader login and revoking)** · Date: 2026-11-28

## Motivation

The learner reads on a KOReader e-reader and wants Mouseion to see that
reading without putting the account password on the device. A **Device** is a
named credential with its own username and password that device protocols
accept instead (ADR 0143, spec #2868).

## Goals

- Add a Device by name from **Devices** in the account panel.
- Show its generated username, its password and the `/kosync` server address
  once, right after adding it. The password is never shown again; a lost one
  means adding another Device.
- List the learner's Devices with name, username, when each was added and when
  it was last seen (Never until it first logs in). A learner sees only their own.
- Log in from KOReader with the Device's credential, and refuse anything else.
- Revoke a lost or retired Device so its credential stops working at once.

## Behaviour

- The name is trimmed, non-empty and at most 60 characters. A refused name
  keeps what was typed.
- The username is a slug of the name plus a short random suffix, such as
  `palma-k3f9`. The password is four groups of four lower-case letters and
  digits, such as `k3f9-m2xq-7bnd-hw4t`, without easily confused characters.
- Only a SHA-256 of KOReader's MD5 key is stored; the password cannot be
  recovered from Mouseion.
- The server address is `http://<host>/kosync` or `https://<host>/kosync`,
  matching the scheme and host the learner is using. Mouseion is meant for the tailnet over plain HTTP (ADR 0009).
- Every listed Device shows a status badge, Active or Revoked; a revoked Device
  stays listed.
- **Revoke** on an active Device is a CSRF-protected POST with no confirmation, styled as a danger button. It is the
  documented exception to confirming destructive actions: it keeps all data, and
  recovery is adding a new Device. It sets the revocation time and returns to the
  list with a message.
- The credential is shown with brief KOReader steps: Progress sync, Custom
  sync server, Login.
- The page and the add response are served with `Cache-Control: no-store`.

## KOReader login

In KOReader open **Progress sync**, choose **Custom sync server** and enter
`http://<host>/kosync`, then choose **Login**. Enter the Device's username and
password exactly as shown when it was added, and press Login. KOReader sends
the username and the MD5 hex of the password in `x-auth-user` and `x-auth-key`
on every request.

- `GET /kosync/users/auth` answers `200 {"authorized":"OK"}` for a valid
  credential. An unknown username, a revoked Device and a wrong password all
  answer the same `401 {"code":2001,"message":"Unauthorized"}`.
- KOReader's **Register** (`POST /kosync/users/create`) is always answered
  `402` without reading the request body; Devices are added only on the Devices page.
- `/kosync` takes only a Device credential. The account password and the
  browser session never open it, and a Device credential opens no web page.
- A successful login records last seen, at most once a minute per Device, and
  the Devices page shows it.
- `Accept: application/vnd.koreader.v1+json` is accepted; a missing or
  different `Accept` is served rather than refused.

### Tailscale notes

Mouseion is reached over the tailnet, so the e-reader must stay connected:

- On Android, keep **Private DNS** on Automatic or Off; a fixed Private DNS
  host stops tailnet names from resolving.
- Exempt Tailscale from battery optimisation so Android does not stop it in
  the background.

## Revoking a Device

Press **Revoke** beside an active Device on the Devices page. Its credential
stops working on the next request: KOReader's Login answers the same `401` as
for a wrong password. The Device is never deleted. It stays in the list marked
Revoked, without a Revoke button, and nothing it sent is removed.

Revoking is final; a revoked credential cannot be restored. To recover, for
example after losing an e-reader, add a new Device and log in with its new
username and password. A Device that is unknown, belongs to another learner or
is already revoked answers not found.
