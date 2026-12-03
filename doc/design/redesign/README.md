# Mouseion redesign ("Lesepult") — brief for the implementation agent

## Repository notes

This handoff was written against an idealised layout. In this repository:

- Stylesheets are authored in `internal/webapp/styles/*.css` and compiled by Tailwind into the committed `internal/webapp/static/app.css` (`make frontend-css`); never edit `static/app.css` by hand.
- The design tokens live in `internal/webapp/styles/tokens.css`. `tokens.json` here mirrors them with a usage note per token.
- Commissioner and Literata (Latin, Latin Extended, Greek, and Greek Extended for Literata) are already self-hosted in `internal/webapp/static/vendor/fonts/` under the family names "Commissioner Variable" and "Literata Variable".
- `--control-line` is a repository addition to the handoff tokens: `--field-line` is below the 3:1 non-text contrast that `doc/design/design-system.md` requires for control boundaries, so input and button borders use `--control-line` instead.
- The `designs/*.dc.html` artboards reference a `support.js` runtime that is not part of the repository; read them as markup and copy references, not as runnable pages.

You are implementing a visual and UX redesign of the Mouseion web app (Go server, server-rendered HTML with htmx, styles in `static/app.css`).

## What is in this folder

| File | What it is |
| --- | --- |
| `HANDOFF.md` | The implementation plan: foundations, shared blocks, page-by-page changes, book states, backend changes, open questions, suggested order. **Start here.** |
| `tokens.css` | Ready-made CSS custom properties (light + dark) for the top of `static/app.css`. |
| `tokens.json` | The same values with a usage note per token. |
| `designs/*.dc.html` | The design source for every screen (desktop, mobile, dark). Read them for exact markup structure, spacing, sizes and copy. |

About `designs/`: each file is a design-tool artboard, not a production page. Markup sits inside `<x-dc>`; `{{name}}` holes and `<sc-for>` / `<sc-if>` are filled from the `renderVals()` script at the bottom of the file (that script also holds the sample data). Inline styles use literal hex values; map them to the variables in `tokens.css`. Rendered views: https://claude.ai/artifact/8gT4SsYY1yxiqF5UFCuCbm (design canvas, if you have access).

## Ground rules

- Work in the order of the "Suggested order" section of `HANDOFF.md`, one step per PR.
- Never hard-code colours again: every colour comes from a `var(--…)` in `tokens.css`.
- Copy in the designs is final unless it is in square brackets (`[duration]`, `[Author]`): those are placeholders to fill from real data.
- All books except "Der ferne Spiegel" in the designs are sample data. Never ship sample data.
- Show local time (Europe/Berlin), never UTC, outside "Technical details".
- There is no in-app reader: reading happens in KOReader. Do not add an "Open book" action.
- Keep accessibility as designed: real `<button>`/`<a>`/`<label>`, `aria-label` on icon-only buttons, 44 px touch targets, text contrast ≥ 4.5:1 in both themes.
- Before changing book-state logic, read `ClassifyBookEvidence` (`internal/domain/book_evidence.go`) and `internal/webapp/library_browse.go`; the state groups are listed in `HANDOFF.md`.
- Raise anything in "Open questions" with the owner before guessing.
