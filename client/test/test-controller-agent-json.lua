-- Unit tests for controller-agent-json.lua (CHANGELOG.md v0.0.43). Run under the eco interpreter (decode
-- needs lua-cjson, which only exists on the Lua 5.4 / lua-eco side): see
-- scripts/dev/test_unit_client_service.sh.

local module_dir = os.getenv("AGENT_MODULE_DIR") or "/mod"
package.path = module_dir .. "/?.lua;" .. package.path

local json = require("controller-agent-json")

local tests_passed = 0
local tests_failed = 0
local COLOR_GREEN, COLOR_RED, COLOR_RESET = "\27[32m", "\27[31m", "\27[0m"

local function assert_eq(name, expected, actual)
    if expected == actual then
        print(COLOR_GREEN .. "✅ [PASS] " .. name .. COLOR_RESET)
        tests_passed = tests_passed + 1
    else
        print(string.format(COLOR_RED .. "❌ [FAIL] %s (Expected: %s, Got: %s)" .. COLOR_RESET, name, tostring(expected), tostring(actual)))
        tests_failed = tests_failed + 1
    end
end

local function assert_true(name, cond) assert_eq(name, true, cond == true) end

print("=== encode (lua-cjson, unchanged) ===")
assert_eq("integer stays an integer", '{"n":5}', json.encode({ n = 5 }))
assert_eq("integral float is written without a fraction (the backend's int fields reject 5.0)", '{"n":5}', json.encode({ n = 5.0 }))
assert_eq("division result (float) is written as an integer", '{"n":5}', json.encode({ n = 10 / 2 }))
assert_eq("fractional float", '{"n":0.5}', json.encode({ n = 0.5 }))
assert_eq("array", '["a","b"]', json.encode({ "a", "b" }))
assert_eq("booleans", '{"b":false}', json.encode({ b = false }))
assert_eq("nil members are omitted", '{"a":1}', json.encode({ a = 1, b = nil }))
assert_eq("string escapes survive a round trip", 'a"b\\c\n\t/é\1', json.decode(json.encode({ s = 'a"b\\c\n\t/é\1' })).s)
assert_eq("a function is an error, not a silent drop", false, (pcall(json.encode, { f = print })))

-- Documented quirk (see docs_dev/client/agent.md#json): cjson cannot tell an empty list from an
-- empty object. This test pins the behavior down - if lua-cjson ever changes it, we want to know
-- (the agent leaves empty lists out of its messages precisely because of this).
assert_eq("QUIRK: an empty table is encoded as an object, not a list", '{"changed":{}}', json.encode({ changed = {} }))

print("=== encode: the agent's real message shapes (compared after decoding - key order is not stable) ===")
local function same(name, value, expected_fields)
    local d = json.decode(json.encode(value))
    for k, v in pairs(expected_fields) do
        assert_eq(name .. ": " .. k, v, d[k])
    end
end
same("task_response", { id = "e76b8e39cd0f6d5a", trigger = "end", result = "ok", rc = 0 },
    { id = "e76b8e39cd0f6d5a", trigger = "end", result = "ok", rc = 0 })
local hb = json.decode(json.encode({ type = "heartbeat", uptime = 4711, mem = { total = 1048576, free = 524288 } }))
assert_eq("heartbeat uptime stays an integer", "integer", math.type(hb.uptime))
assert_eq("heartbeat mem.total", 1048576, hb.mem.total)
local rb = json.decode(json.encode({ id = "t1", event = "end", rollback_success = false }))
assert_eq("rollback_success=false is reported (distinct from absent)", false, rb.rollback_success)
local cfg = json.decode(json.encode({ id = "t1", event = "end", changed = { "/etc/config/network" }, result_verify = { "out" } }))
assert_eq("non-empty lists stay lists", "/etc/config/network", cfg.changed[1])
assert_eq("list of command outputs", "out", cfg.result_verify[1])

print("=== decode ===")
local d = json.decode('{"id":"t1","n":7,"f":1.5,"l":[1,2],"e":[],"s":"x","b":true}')
assert_true("valid JSON decodes", d ~= nil)
assert_eq("string member", "t1", d.id)
assert_eq("integer member stays an integer", "integer", math.type(d.n))
assert_eq("integer value", 7, d.n)
assert_eq("float member", 1.5, d.f)
assert_eq("array member", 2, #d.l)
assert_eq("empty array member is an empty table", "table", type(d.e))
assert_eq("boolean member", true, d.b)

local null_obj = json.decode('{"a":null,"b":1}')
assert_eq("null object member is simply absent (cjson would return a truthy sentinel)", nil, null_obj.a)
assert_eq("other members unaffected", 1, null_obj.b)
local null_arr = json.decode('[1,null,3]')
assert_eq("null array elements are dropped", 2, #null_arr)
assert_eq("array order kept around the dropped null", 3, null_arr[2])
local nested = json.decode('{"o":{"x":null,"y":[null,2]}}')
assert_eq("nulls are stripped at every depth (object)", nil, nested.o.x)
assert_eq("nulls are stripped at every depth (array)", 2, nested.o.y[1])

local bad, err = json.decode("{not json")
assert_eq("invalid JSON returns nil (cjson raises)", nil, bad)
assert_true("... with an error message", type(err) == "string" and #err > 0)
assert_eq("empty string returns nil", nil, (json.decode("")))
assert_eq("non-string input returns nil", nil, (json.decode(nil)))
assert_eq("a scalar document decodes", 5, json.decode("5"))

print("=== round trips ===")
local payload = { id = "abc", task = "echo 'q\"uote'\n", triggers = { "start", "end" }, persist = true, n = 3 }
local back = json.decode(json.encode(payload))
assert_eq("string with quotes/newline survives", payload.task, back.task)
assert_eq("array survives", "end", back.triggers[2])
assert_eq("boolean survives", true, back.persist)
assert_eq("integer survives", 3, back.n)
local files = json.decode(json.encode({ files = { ["/etc/config/system"] = "config system\n\toption hostname 'x'\n" } }))
assert_eq("config file content with tabs/newlines survives", "config system\n\toption hostname 'x'\n", files.files["/etc/config/system"])

print(string.format("\n%s=== Test Results: %d Passed, %d Failed ===%s",
    tests_failed == 0 and COLOR_GREEN or COLOR_RED, tests_passed, tests_failed, COLOR_RESET))
os.exit(tests_failed == 0 and 0 or 1)
