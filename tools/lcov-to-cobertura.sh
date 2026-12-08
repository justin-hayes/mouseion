#!/usr/bin/env bash
# Converts an LCOV report on stdin to the minimal Cobertura XML diff-cover reads,
# on stdout, for tools/coverage-new.sh: diff-cover does not mix LCOV and XML
# reports in one run. Only line coverage is converted: one <class> per SF
# record, named by its path, and one <line> per DA record with its hit count.
# The behavior is tested by tools/coverage-new_test.sh.
set -euo pipefail

awk '
function escape(s) {
  gsub(/&/, "\\&amp;", s); gsub(/</, "\\&lt;", s); gsub(/"/, "\\&quot;", s)
  return s
}
BEGIN {
  print "<?xml version=\"1.0\" ?>"
  print "<coverage><sources><source>.</source></sources><packages><package><classes>"
}
/^SF:/ {
  if (open) print "</lines></class>"
  path = escape(substr($0, 4))
  printf "<class name=\"%s\" filename=\"%s\"><lines>\n", path, path
  open = 1
}
/^DA:/ && open {
  split(substr($0, 4), da, ",")
  printf "<line number=\"%d\" hits=\"%d\"/>\n", da[1], da[2]
}
/^end_of_record$/ && open { print "</lines></class>"; open = 0 }
END {
  if (open) print "</lines></class>"
  print "</classes></package></packages></coverage>"
}
'
