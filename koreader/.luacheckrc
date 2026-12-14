std = "luajit"
max_line_length = false
-- Luacheck has no cognitive-complexity check, so a path count is the only
-- complexity limit available for Lua. 15 matches the limit the other
-- languages use.
max_cyclomatic_complexity = 15
globals = {}
-- busted's globals, in the specs only.
files["spec"] = { std = "+busted" }
-- Settings-file fixtures are data, some deliberately not valid Lua.
exclude_files = { "contract/**" }
