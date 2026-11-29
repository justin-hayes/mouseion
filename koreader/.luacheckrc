std = "luajit"
max_line_length = false
globals = {}
-- busted's globals, in the specs only.
files["spec"] = { std = "+busted" }
-- Settings-file fixtures are data, some deliberately not valid Lua.
exclude_files = { "contract/**" }
