# PROTOTYPE: agent comparison report

Throwaway code for #4371. Never merge it. It holds no data.

Decided: layout B (decision brief), with A's table as supporting detail.

Run in a private scratch directory, not in the repository, because the
intermediate files contain transcripts:

1. Export issues to `issues.jsonl` (one GraphQL issue node per line: number,
   title, createdAt, closedAt, parent, subIssues.totalCount, labels,
   closedByPullRequestsReferences).
2. `python3 ext.py` writes `sessions.jsonl` from OpenCode's local database.
3. `python3 report.py` writes `report.html`; use `?variant=A|B|C`.

`notHard.json` (optional) lists review session ids whose "hard finding" flag was
read by hand and found false. Without it, the rates come out slightly higher
than the ones reported on #4371.
