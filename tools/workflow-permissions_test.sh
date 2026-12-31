#!/usr/bin/env bash
# Tests tools/workflow-permissions.sh against fixture workflow directories.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/workflow-permissions.sh"
repo_root="$(cd "$(dirname "$0")/.." && pwd)"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# reset creates an empty fixture workflow directory.
reset() {
  rm -rf "$work/workflows"
  mkdir -p "$work/workflows"
}

# write_workflow <name> writes stdin to $work/workflows/<name>.
write_workflow() {
  local file=$1
  cat > "$work/workflows/$file"
}

# run_check <pass|fail> <description>
run_check() {
  local want=$1 name=$2 got=pass
  "$script" "$work/workflows" > /dev/null 2> "$work/stderr" || got=fail
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
    sed 's/^/  /' "$work/stderr" >&2
    failures=$((failures + 1))
  fi
}

# expect_failure <description> <needle>...
expect_failure() {
  local name=$1 needle
  shift
  run_check fail "$name"
  for needle in "$@"; do
    if ! grep -Fq -- "$needle" "$work/stderr"; then
      echo "FAIL: $name: stderr does not name '$needle'" >&2
      sed 's/^/  /' "$work/stderr" >&2
      failures=$((failures + 1))
    fi
  done
}

# The release, dictionary and main-build publishing jobs are the only ones
# allowed to grant packages: write; only the release publishing job may write
# contents.
reset
write_workflow release.yml <<'YAML'
name: Release
on:
  push:
    tags: ['v*']
permissions: {}
jobs:
  publish:
    runs-on: ubuntu-24.04
    permissions:
      contents: write
      packages: write
    steps: []
  verify:
    runs-on: ubuntu-24.04
    permissions: {}
    steps: []
YAML
write_workflow dictionary.yml <<'YAML'
name: Dictionary
on: workflow_dispatch
permissions: {}
jobs:
  publish:
    runs-on: ubuntu-24.04
    permissions:
      contents: read
      packages: write
    steps: []
YAML
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      contents: read
    steps: []
YAML
write_workflow main-build.yml <<'YAML'
name: Main build
permissions: {}
jobs:
  plan:
    permissions:
      contents: read
    steps: []
  publish:
    permissions:
      contents: read
      packages: write
    steps: []
  verify:
    permissions: {}
    steps: []
YAML
run_check pass "release, dictionary and main-build publish may write packages"

# The release verify job runs with no permissions; granting it packages or
# contents write fails like any other release job.
reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
  verify:
    permissions:
      packages: write
    steps: []
YAML
expect_failure "release verify job may not write packages" \
  "release.yml" "job verify permissions" "packages: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
  verify:
    permissions:
      contents: write
    steps: []
YAML
expect_failure "release verify job may not write contents" \
  "release.yml" "job verify permissions" "contents: write"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      contents: read
      issues: write
    steps: []
YAML
write_workflow no-permissions.yml <<'YAML'
name: No permissions block
jobs:
  job:
    steps: []
YAML
run_check pass "read-only, absent and unrelated write grants pass"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      contents: read
      # packages: write
    steps:
      - run: echo "contents: write" # not a permission grant
YAML
run_check pass "comments never count as permission grants"

# Workflow-level permissions apply to every job, so neither allowlisted file
# may grant packages or contents write there.
reset
write_workflow release.yml <<'YAML'
name: Release
permissions:
  packages: write
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
YAML
expect_failure "workflow-level packages write fails even in release.yml" \
  "release.yml" "workflow-level permissions" "packages: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: { contents: write }
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
YAML
expect_failure "inline workflow-level contents write fails" \
  "release.yml" "workflow-level permissions" "contents: write"

reset
write_workflow ci.yml <<'YAML'
name: CI
on: pull_request
permissions:
  contents: write
jobs:
  ci:
    permissions:
      contents: read
    steps: []
YAML
expect_failure "top-level workflow contents write in another workflow fails" \
  "ci.yml" "workflow-level permissions" "contents: write"

# Any other workflow or job that grants write fails.
reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
YAML
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      contents: read
      packages: write
    steps: []
YAML
expect_failure "packages write in another workflow fails" \
  "ci.yml" "job ci permissions" "packages: write"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      contents: write
    steps: []
YAML
expect_failure "contents write in another workflow fails" \
  "ci.yml" "job ci permissions" "contents: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
  other:
    permissions:
      contents: read
      packages: write
    steps: []
YAML
expect_failure "packages write in another release job fails" \
  "release.yml" "job other permissions" "packages: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  other:
    permissions:
      contents: write
      packages: read
    steps: []
YAML
expect_failure "contents write in another release job fails" \
  "release.yml" "job other permissions" "contents: write"

# The dictionary publishing job may write packages but not release contents.
reset
write_workflow dictionary.yml <<'YAML'
name: Dictionary
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
YAML
expect_failure "dictionary publish may not write contents" \
  "dictionary.yml" "job publish permissions" "contents: write"

reset
write_workflow dictionary.yml <<'YAML'
name: Dictionary
permissions: {}
jobs:
  other:
    permissions:
      packages: write
    steps: []
YAML
expect_failure "dictionary only allows packages write in job publish" \
  "dictionary.yml" "job other permissions" "packages: write"

# The main-build publish job may write packages, but not contents; no other
# main-build job may write packages.
reset
write_workflow main-build.yml <<'YAML'
name: Main build
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: write
    steps: []
YAML
expect_failure "main-build publish may not write contents" \
  "main-build.yml" "job publish permissions" "contents: write"

reset
write_workflow main-build.yml <<'YAML'
name: Main build
permissions: {}
jobs:
  publish:
    permissions:
      contents: read
      packages: write
    steps: []
  verify:
    permissions:
      packages: write
    steps: []
YAML
expect_failure "main-build verify job may not write packages" \
  "main-build.yml" "job verify permissions" "packages: write"

reset
write_workflow main-build.yml <<'YAML'
name: Main build
on: workflow_dispatch
permissions:
  packages: write
jobs:
  publish:
    permissions:
      contents: read
      packages: write
    steps: []
YAML
expect_failure "workflow-level packages write fails in main-build.yml" \
  "main-build.yml" "workflow-level permissions" "packages: write"

# Both .yml and .yaml are scanned, quoted values and trailing comments are
# parsed, and inline permission mappings get the same checks.
reset
write_workflow ci.yaml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      packages: write
    steps: []
YAML
expect_failure "yaml workflow extension is scanned" \
  "ci.yaml" "job ci permissions" "packages: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions: { contents: "write", packages: 'write' } # release notes
    steps: []
YAML
run_check pass "quoted inline release publish permissions pass"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions: { packages: write }
    steps: []
YAML
expect_failure "inline packages write in another workflow fails" \
  "ci.yml" "job ci permissions" "packages: write"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions:
      contents: write
      packages: "write" # notes and packages
    steps: []
YAML
run_check pass "quoted block values and trailing comments pass"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions: write-all
    steps: []
YAML
expect_failure "write-all fails" \
  "release.yml" "job publish permissions" "write-all"

# Unsupported YAML permission forms must fail instead of slipping past the
# audit: quoted keys, flow mappings with quoted keys, and multiline flow maps.
reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      "packages": write
    steps: []
YAML
expect_failure "quoted packages key in a job permissions block fails" \
  "ci.yml" "quoted mapping key"

reset
write_workflow release.yml <<'YAML'
name: Release
"permissions":
  packages: write
jobs:
  publish:
    permissions: {}
    steps: []
YAML
expect_failure "quoted top-level permissions key fails" \
  "release.yml" "quoted mapping key"

reset
write_workflow release.yml <<'YAML'
name: Release
permissions: {}
jobs:
  publish:
    permissions: {
      contents: write,
      packages: write
    }
    steps: []
YAML
expect_failure "multiline flow permissions mapping fails" \
  "release.yml" "multiline or malformed permissions flow mapping"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions:
      { "packages": write }
    steps: []
YAML
expect_failure "flow mapping inside a block permissions form fails" \
  "ci.yml" "unsupported permissions mapping syntax"

reset
write_workflow ci.yml <<'YAML'
name: CI
permissions: {}
jobs:
  ci:
    permissions: { "packages": write }
    steps: []
YAML
expect_failure "quoted key in an inline permissions flow mapping fails" \
  "ci.yml" "quoted permissions key"

# The repository's own workflows must pass.
if "$script" "$repo_root/.github/workflows" > /dev/null 2> "$work/stderr"; then
  echo "ok   repository workflows pass"
else
  echo "FAIL repository workflows do not pass" >&2
  sed 's/^/  /' "$work/stderr" >&2
  failures=$((failures + 1))
fi

# The main build's last job holds the only credential for the platform (ADR
# 0214), so pin what guards it.
main_build="$repo_root/.github/workflows/main-build.yml"
start_job=$(awk '/^  [A-Za-z0-9_-]+:$/ { in_job = ($1 == "start-update:") } in_job' "$main_build")
for line in \
  '    needs: [publish, verify]' \
  "    if: needs.publish.outputs.published == 'true'" \
  '    permissions: {}' \
  '      name: platform-start'; do
  if ! grep -Fxq -- "$line" <<< "$start_job"; then
    echo "FAIL main-build start-update job lacks '$line'" >&2
    failures=$((failures + 1))
  fi
done
if grep -q 'uses: actions/checkout' <<< "$start_job"; then
  echo "FAIL main-build start-update job checks out code" >&2
  failures=$((failures + 1))
fi
if (($(cat "$repo_root"/.github/workflows/*.y*ml | grep -c 'platform-start') != 1)); then
  echo "FAIL only the start-update job may use the environment platform-start" >&2
  failures=$((failures + 1))
fi

if ((failures > 0)); then
  exit 1
fi
echo "workflow-permissions: all cases pass"
