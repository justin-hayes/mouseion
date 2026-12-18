# Installed app

Status: **Accepted; not implemented. Blocked by HTTPS ([ADR 0201](../adr/0201-mouseion-is-served-over-https.md))** · Date: 2026-12-18 · Decisions:
[ADR 0201](../adr/0201-mouseion-is-served-over-https.md)

## Motivation

The learner studies and reads on a phone (Study is phone-first, ADR 0134) and
wants Mouseion on the home screen: one tap to open it, in its own window,
without the browser's address bar and tabs. Mouseion's layout already targets
phones (390px designs, 44px touch targets, `viewport-fit=cover`); what is
missing is what lets a phone install it.

An **Installed app** is Mouseion added to a phone's home screen. It is the web
app, signed in like any browser with the ordinary session, and is not a
Device: it has no device credential and does not appear among the learner's
Devices.

## Prerequisite

Phones offer installation only to a secure context. Mouseion is served over
HTTPS first (ADR 0201); nothing here ships before that.

## Behaviour

- **Platforms.** Android Chrome, through the web app manifest and the browser's
  own install prompt, and iOS Safari, through Share → Add to Home Screen.
  Mouseion adds no install button or banner of its own.
- **Manifest.** A web app manifest linked from every page:
  - `name` and `short_name` "Mouseion".
  - `start_url` `/` and `scope` `/`: the Installed app opens where `/` does
    (Reading), and every Mouseion page stays inside its window.
  - `display` `standalone`.
  - `theme_color` and `background_color` the light `--ground` (`#F5F6F3`).
  - One `shortcuts` entry, **Study**, opening `/study` (Android long-press).
- **Icons.** A placeholder mark until the learner supplies one: the Greek
  capital **Μ** in the wordmark's typeface, in ink on the light `--ground`,
  inside the maskable safe zone. Sizes: 512px maskable and 192px PNGs for the
  manifest, a 180px `apple-touch-icon`, and a favicon. Manifest icons cannot
  follow the theme, so one light version serves both.
- **Status bar colour.** Pages carry `<meta name="theme-color">` per
  `prefers-color-scheme`: `#F5F6F3` light, `#12181E` dark. When the learner
  forces a theme (`data-theme` on `<html>`), the page carries a single tag for
  that theme instead, so the status bar matches what the page shows.
- **iOS.** `apple-mobile-web-app-capable`, an `apple-mobile-web-app-title` of
  "Mouseion" and a status-bar style that lets the page's own colour show. In
  standalone mode the page's chrome respects the safe-area insets, so neither
  the status bar nor the home indicator covers content; the bottom tab bar is
  checked in particular.
- **Online only.** There is no service worker and no offline page. Without a
  connection the Installed app fails as a browser tab would.
- **Signing in.** The Installed app uses the session cookie. On iOS a
  home-screen app keeps its own cookie store, separate from Safari's, so the
  learner may have to sign in once inside it.

## Non-goals

- Offline use, an offline page, or caching the app shell (Study is online only,
  `study.md`).
- Push notifications and badges.
- A native app or an app-store listing.
- Treating the phone as a Device, or giving it a device credential.
- A Content-Security-Policy; it is separate work (ADR 0201 §5).
