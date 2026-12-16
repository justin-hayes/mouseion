#!/usr/bin/env bash
# Maps changed paths to the CI check classes that must run.
#
# Reads one changed path per line on stdin, or runs with --all for manual
# dispatch. Prints GitHub Actions outputs (key=true|false) on stdout and a
# per-path reason on stderr. Any path that matches no rule runs every class,
# so a new input fails safe. The rules and the expected job selection for each
# change class are documented in doc/development.md ("CI change classes");
# update both together and extend tools/ci-changes_test.sh.
#
# Classes:
#   go         Go build, Go test, Go lint, and integration tests
#   python     NLP build, test, and lint; the Calibre plugin's lint and tests
#   lua        the KOReader plugin's luacheck and busted tests
#   generated  regeneration of templ, protobuf, and sqlc, and the committed outputs
#   frontend   stylesheet generation and template/static asset checks
#   browser    the Playwright browser smoke suite and the fixture server it runs
#   build      derived: any of go, python, generated, or frontend
#   tools      derived: a tools/ change; the Changes job runs every tools/*_test.sh
#   workflows  derived: a .github/workflows/ change; the Changes job runs actionlint
set -euo pipefail

CLASSES=(go python lua generated frontend browser)
declare -A on=()
tools_changed=0
workflows_changed=0

mark() {
  local class
  for class in "$@"; do on[$class]=1; done
}

mark_all() {
  mark "${CLASSES[@]}"
}

# classify records which classes one changed path affects.
classify() {
  local path=$1 reason
  case "$path" in
    # The screenshot project's Compose file is a dependency manifest, so it
    # runs the browser class (and the Renovate extraction job) rather than the
    # docs/screenshot class below.
    e2e/screenshot/compose*.yaml)
      mark browser
      echo "screenshot compose manifest: $path" >&2 ;;

    # Documentation and the rest of the screenshot-only project are not inputs
    # to any check.
    # SECURITY.md precedes *.md deliberately: ShellCheck reports the later arm
    # as unreachable otherwise (SC2221/SC2222), and both match the same paths.
    doc/* | SECURITY.md | *.md | CITATION.cff | LICENSE | e2e/screenshot/*)
      echo "docs/screenshot: $path" >&2 ;;

    # Mise installs the tools every check uses: golangci-lint, uv, protoc, sqlc,
    # Node, Biome, ShellCheck, and Tailwind. A version bump can change any
    # check's result, so both the tool table and its lock run every class.
    mise.toml | mise.lock)
      mark_all
      echo "mise tool pins: $path" >&2 ;;

    # Build tooling, the workflow, and the Renovate config can change how every
    # check behaves. Only a tools/ change marks the tools class and only a
    # workflow change marks the workflows class, so unrelated changes do not run
    # their checks.
    Makefile | tools/* | .github/workflows/* | renovate.json5)
      mark_all
      case "$path" in
        tools/*) tools_changed=1 ;;
        .github/workflows/*) workflows_changed=1 ;;
      esac
      reason="build tooling"
      [[ $path == renovate.json5 ]] && reason="renovate config"
      echo "$reason: $path" >&2 ;;

    # Go tests read these NLP expectations at runtime.
    nlp/tests/testdata/* | nlp/testdata/*)
      mark go python
      echo "nlp data read by Go tests: $path" >&2 ;;
    nlp/pyproject.toml | nlp/uv.lock)
      mark python generated
      echo "python dependencies: $path" >&2 ;;
    nlp/*)
      mark python
      echo "nlp: $path" >&2 ;;

    # The Calibre plugin: its own tests and settings only run its Python checks.
    # Everything else under it is embedded into the server (calibre-plugin/embed.go)
    # and served as the plugin download, so it also rebuilds the server.
    calibre-plugin/tests/* | calibre-plugin/pyproject.toml)
      mark python
      echo "calibre plugin checks: $path" >&2 ;;
    # The shared push contract fixtures are replayed by the Go integration tests
    # and checked by the plugin tests; they are not embedded.
    calibre-plugin/contract/*)
      mark python go
      echo "calibre plugin contract fixtures: $path" >&2 ;;
    calibre-plugin/*_test.go)
      mark go
      echo "calibre plugin Go test: $path" >&2 ;;
    calibre-plugin/*)
      mark python go browser
      echo "calibre plugin (embedded in the server): $path" >&2 ;;

    # The KOReader plugin: its specs and linter settings only run the Lua checks.
    # Everything under mouseion.koplugin is embedded into the server
    # (koreader/embed.go) and served as the plugin download, so it also rebuilds
    # the server and runs the browser suite.
    koreader/spec/* | koreader/.busted | koreader/.luacheckrc)
      mark lua
      echo "koreader plugin checks: $path" >&2 ;;
    # The shared contract fixtures are replayed by the Go integration tests and
    # checked by the plugin specs; they are not embedded.
    koreader/contract/*)
      mark lua go
      echo "koreader plugin contract fixtures: $path" >&2 ;;
    koreader/*_test.go)
      mark go
      echo "koreader plugin Go test: $path" >&2 ;;
    koreader/mouseion.koplugin/*)
      mark lua go browser
      echo "koreader plugin (embedded in the server): $path" >&2 ;;
    koreader/*)
      mark lua go browser
      echo "koreader plugin embed package: $path" >&2 ;;

    # Browser suite inputs. Shared npm configuration is browser-only; the
    # screenshot project's dependency on it is covered by the rule above.
    e2e/tests/* | e2e/support/* | e2e/playwright.config.ts | e2e/tsconfig.json | e2e/package.json | e2e/package-lock.json)
      mark browser
      echo "browser suite: $path" >&2 ;;

    # Go test inputs never reach a binary, so they only run Go checks.
    *_test.go | internal/analyzer/analyzertest/* | internal/testutil/* | internal/testwrite/* | */testdata/* | */testfixtures/*)
      mark go
      echo "go test input: $path" >&2 ;;

    # The fixture server is the browser suite's binary.
    cmd/fixtureserver/*)
      mark go browser
      echo "fixture server: $path" >&2 ;;
    cmd/*)
      mark go
      echo "go command: $path" >&2 ;;

    # The first-party JavaScript lint configuration only runs the frontend checks.
    biome.json | biome.jsonc)
      mark frontend
      echo "JavaScript lint configuration: $path" >&2 ;;

    # Embedded frontend assets and templates are compiled into the server.
    internal/webapp/styles/*)
      mark frontend
      echo "stylesheet source: $path" >&2 ;;
    internal/webapp/static/*)
      mark go frontend browser
      echo "embedded static asset: $path" >&2 ;;
    *.templ)
      mark go frontend browser generated
      echo "template (internal/webapp/*_templ.go is its output): $path" >&2 ;;
    internal/webapp/components.go)
      mark go frontend browser
      echo "stylesheet class source: $path" >&2 ;;
    internal/canonicalization/german_post1996.json)
      mark go browser
      echo "embedded data: $path" >&2 ;;
    # The Greek doublet table is embedded in the Go profile and read by the
    # producer's Python loader, so a table-only change must run both sides.
    internal/canonicalization/greek_doublets.json)
      mark go python browser
      echo "embedded Greek artifact read by the producer: $path" >&2 ;;
    # Generated by tools/generate-study-frequency.py; the generated class
    # reproduces the committed tables.
    internal/domain/studyfrequency/*)
      mark go browser generated
      echo "embedded Study frequency data and its notice: $path" >&2 ;;

    # Generated code is committed, so each output is checked against its generator.
    gen/go/* | gen/sqlc/* | internal/webapp/*_templ.go)
      mark go browser generated
      echo "generated Go: $path" >&2 ;;
    gen/python/*)
      mark python generated
      echo "generated Python: $path" >&2 ;;
    proto/*)
      mark generated go python
      echo "generator input (gen/go and gen/python are its outputs): $path" >&2 ;;
    sqlc/* | sqlc.yaml)
      mark generated go
      echo "generator input (gen/sqlc is its output): $path" >&2 ;;
    migrations/*)
      mark go browser generated
      echo "migration (embedded and sqlc input): $path" >&2 ;;
    go.mod | go.sum)
      mark go browser generated
      echo "Go dependencies: $path" >&2 ;;
    .golangci.yml)
      mark go
      echo "Go lint configuration: $path" >&2 ;;

    # The fixture server's transitive internal packages, which the binary compiles.
    internal/*)
      mark go browser
      echo "internal package: $path" >&2 ;;

    *)
      mark_all
      echo "unclassified, running every check: $path" >&2 ;;
  esac
}

if [[ "${1:-}" == "--all" ]]; then
  mark_all
  tools_changed=1
  workflows_changed=1
  echo "manual dispatch: running every check" >&2
else
  while IFS= read -r path; do
    [[ -n "$path" ]] || continue
    classify "$path"
  done
fi

for class in "${CLASSES[@]}"; do
  if [[ -n "${on[$class]:-}" ]]; then echo "$class=true"; else echo "$class=false"; fi
done
if [[ -n "${on[go]:-}${on[python]:-}${on[generated]:-}${on[frontend]:-}" ]]; then
  echo "build=true"
else
  echo "build=false"
fi
if [[ "$tools_changed" == 1 ]]; then echo "tools=true"; else echo "tools=false"; fi
if [[ "$workflows_changed" == 1 ]]; then echo "workflows=true"; else echo "workflows=false"; fi
