-- A stand-in for KOReader's lua-ljsqlite3 over the system libsqlite3 (the same
-- way KOReader binds it: LuaJIT FFI), with the calls Vocabulary Builder's own code
-- makes: open, exec, rowexec and close. Test-only.
local ffi = require("ffi")
local lib = ffi.load("sqlite3.so.0")

ffi.cdef[[
typedef struct sqlite3 sqlite3;
typedef struct sqlite3_stmt sqlite3_stmt;
int sqlite3_open_v2(const char *filename, sqlite3 **db, int flags, const char *vfs);
int sqlite3_close(sqlite3 *db);
int sqlite3_exec(sqlite3 *db, const char *sql, void *cb, void *arg, char **err);
int sqlite3_prepare_v2(sqlite3 *db, const char *sql, int n, sqlite3_stmt **stmt, const char **tail);
int sqlite3_step(sqlite3_stmt *stmt);
int sqlite3_finalize(sqlite3_stmt *stmt);
int sqlite3_column_count(sqlite3_stmt *stmt);
const char *sqlite3_column_name(sqlite3_stmt *stmt, int i);
int sqlite3_column_type(sqlite3_stmt *stmt, int i);
int64_t sqlite3_column_int64(sqlite3_stmt *stmt, int i);
const unsigned char *sqlite3_column_text(sqlite3_stmt *stmt, int i);
const char *sqlite3_errmsg(sqlite3 *db);
]]

local READONLY, READWRITE_CREATE, ROW, NULL_TYPE, INTEGER_TYPE = 1, 6, 100, 5, 1

local Conn = {}
Conn.__index = Conn

local function open(path, mode)
    local handle = ffi.new("sqlite3*[1]")
    local flags = mode == "ro" and READONLY or READWRITE_CREATE
    if lib.sqlite3_open_v2(path, handle, flags, nil) ~= 0 then
        local message = ffi.string(lib.sqlite3_errmsg(handle[0]))
        lib.sqlite3_close(handle[0])
        error("unable to open database: " .. message)
    end
    return setmetatable({ db = handle[0] }, Conn)
end

--- Columns keyed by name, each an array of the rows' values; nil without rows.
local function query(self, sql)
    local stmt = ffi.new("sqlite3_stmt*[1]")
    if lib.sqlite3_prepare_v2(self.db, sql, -1, stmt, nil) ~= 0 then
        error(ffi.string(lib.sqlite3_errmsg(self.db)))
    end
    local columns, names, count = {}, {}, lib.sqlite3_column_count(stmt[0])
    for i = 0, count - 1 do
        names[i] = ffi.string(lib.sqlite3_column_name(stmt[0], i))
        columns[names[i]] = {}
    end
    local rows = 0
    while lib.sqlite3_step(stmt[0]) == ROW do
        rows = rows + 1
        for i = 0, count - 1 do
            local value
            local kind = lib.sqlite3_column_type(stmt[0], i)
            if kind == INTEGER_TYPE then
                value = lib.sqlite3_column_int64(stmt[0], i)
            elseif kind ~= NULL_TYPE then
                value = ffi.string(lib.sqlite3_column_text(stmt[0], i))
            end
            columns[names[i]][rows] = value
        end
    end
    lib.sqlite3_finalize(stmt[0])
    if rows == 0 then
        return nil
    end
    return columns
end

function Conn:exec(sql)
    if sql:match("^%s*[SsPp][EeRr][LlAa]") and (sql:match("^%s*[Ss][Ee][Ll][Ee][Cc][Tt]") or sql:match("^%s*[Pp][Rr][Aa][Gg][Mm][Aa]")) then
        return query(self, sql)
    end
    if lib.sqlite3_exec(self.db, sql, nil, nil, nil) ~= 0 then
        error(ffi.string(lib.sqlite3_errmsg(self.db)))
    end
end

function Conn:rowexec(sql)
    local columns = query(self, sql)
    if not columns then
        return nil
    end
    local _, values = next(columns)
    return values[1]
end

function Conn:close()
    lib.sqlite3_close(self.db)
end

return { open = open }
