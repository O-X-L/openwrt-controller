#!/usr/bin/lua5.4

-- Unit tests for controller-agent-mqtt.lua (CHANGELOG.md v0.0.43). The module runs on lua-eco's Lua 5.4
-- interpreter, so unlike test-controller-agent.lua these run under Lua 5.4.
--
-- Everything lua-eco provides (scheduler, mqtt client, dns, socket) is replaced by a fake
-- "world" with VIRTUAL time, injected through the module's `deps` argument - so reconnect
-- backoff, watchdogs and timeouts are tested in milliseconds and deterministically. The real
-- lua-eco 3.x/4.x behavior is covered by scripts/dev/test_integration_device_network.sh and
-- scripts/dev/test_integration_device_tls.sh, which run the same module against both versions.

local module_dir = os.getenv("AGENT_MODULE_DIR") or "/mod"
package.path = module_dir .. "/?.lua;" .. package.path

local Mqtt = require("controller-agent-mqtt")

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

local function log_has(w, needle)
    for _, l in ipairs(w.logs) do
        if l:find(needle, 1, true) then return true end
    end
    return false
end

local function log_count(w, needle)
    local n = 0
    for _, l in ipairs(w.logs) do
        if l:find(needle, 1, true) then n = n + 1 end
    end
    return n
end

-- ---------------------------------------------------------------------------
-- Fake world: virtual-time scheduler + fake eco.mqtt / eco.dns / eco.socket
-- ---------------------------------------------------------------------------
local function new_world(fail_value)
    -- fail_value: what a failing publish() returns - false (eco 3.x) or nil (eco 4.x)
    local w = { time = 0, tasks = {}, clients = {}, logs = {}, dns_calls = {}, dns_records = {} }

    local eco = {}
    local function resume(t)
        local prev = w.current
        w.current = t
        local ok, err = coroutine.resume(t.co)
        w.current = prev
        if not ok then error(err, 0) end
    end
    function eco.run(fn)
        local t = { co = coroutine.create(fn), wake = 0 }
        w.tasks[#w.tasks + 1] = t
        resume(t)
        return t.co
    end
    function eco.sleep(s)
        w.current.wake = w.time + s
        coroutine.yield()
    end
    w.eco = eco

    -- advance virtual time, resuming every task whose sleep elapsed
    function w.advance(secs)
        local target = w.time + secs
        while w.time < target - 1e-9 do
            w.time = w.time + 0.25
            local snapshot = {}
            for i, t in ipairs(w.tasks) do snapshot[i] = t end
            for _, t in ipairs(snapshot) do
                if coroutine.status(t.co) == "suspended" and t.wake <= w.time + 1e-9 then resume(t) end
            end
        end
    end

    local mqtt = {}
    function mqtt.new(opts)
        local c = { opts = opts, handlers = {}, published = {}, subscribed = {}, wait_for_puback = {},
                    stopped = false, up = false, next_mid = 1, closed_by_module = false }
        function c:on(h) for k, v in pairs(h) do self.handlers[k] = v end end
        function c:run()
            while not self.stopped do eco.sleep(0.1) end
        end
        function c:close() self.stopped = true; self.closed_by_module = true end
        function c:subscribe(topic, qos) self.subscribed[#self.subscribed + 1] = { topic, qos } end
        function c:publish(topic, payload, qos)
            if not self.up then return fail_value end
            local m = { topic = topic, payload = payload, qos = qos }
            self.published[#self.published + 1] = m
            if qos == 1 then
                m.mid = self.next_mid
                -- (a test may have removed the table to simulate an eco without this internal)
                if self.wait_for_puback then self.wait_for_puback[self.next_mid] = true end
                self.next_mid = self.next_mid + 1
            end
            return true
        end
        -- test controls
        function c:_connack(rc)
            if rc == 0 then self.up = true end
            self.handlers.conack({ rc = rc, reason = "reason-" .. rc })
        end
        function c:_ack(n) -- acknowledge the n oldest unacked QoS1 publishes
            local mids = {}
            for mid in pairs(self.wait_for_puback) do mids[#mids + 1] = mid end
            table.sort(mids)
            for i = 1, math.min(n, #mids) do self.wait_for_puback[mids[i]] = nil end
        end
        function c:_ack_all() self.wait_for_puback = {} end
        function c:_die(reason)
            self.up = false
            self.handlers.error(reason or "closed")
            self.stopped = true
        end
        function c:topics()
            local t = {}
            for _, m in ipairs(self.published) do t[#t + 1] = m.topic end
            return table.concat(t, ",")
        end
        w.clients[#w.clients + 1] = c
        return c
    end
    w.mqtt = mqtt

    w.dns = {
        TYPE_A = 1, TYPE_AAAA = 28,
        query = function(name, opts)
            w.dns_calls[#w.dns_calls + 1] = { name = name, type = opts.type }
            return w.dns_records[name .. "/" .. opts.type]
        end,
    }
    w.socket = {
        is_ipv4_address = function(s) return s:match("^%d+%.%d+%.%d+%.%d+$") ~= nil end,
        is_ipv6_address = function(s) return s:find(":", 1, true) ~= nil end,
    }

    function w.last() return w.clients[#w.clients] end

    -- advance until a NEW client has been created (the next reconnect attempt); returns the wait
    function w.advance_to_next_client(max_secs)
        local before, start = #w.clients, w.time
        while #w.clients == before and w.time - start < max_secs do w.advance(0.25) end
        return w.time - start
    end
    return w
end

local function new_module(w, overrides)
    local opts = {
        host = "10.0.0.1", port = 8883,
        ca = "/ca.crt", cert = "/client.crt", key = "/client.key",
        client_id = "dev1", username = "dev1", password = "secret",
        log = function(msg) w.logs[#w.logs + 1] = msg end,
        -- never the module's default (os.exit): a stuck-connect event must not kill the test runner
        on_stuck = function() w.stuck = (w.stuck or 0) + 1 end,
    }
    for k, v in pairs(overrides or {}) do opts[k] = v end
    local deps = { eco = w.eco, mqtt = w.mqtt, dns = w.dns, socket = w.socket, now = function() return w.time end }
    return Mqtt.new(opts, deps)
end

-- ---------------------------------------------------------------------------
print("=== eco version compat ===")
-- ---------------------------------------------------------------------------
do
    local marker3 = { version = "3.x global" }
    rawset(_G, "eco", marker3)
    assert_eq("eco 3.x: found as a global", marker3, Mqtt._load_eco())

    rawset(_G, "eco", nil)
    local marker4 = { version = "4.x module" }
    package.loaded["eco"] = nil
    package.preload["eco"] = function() return marker4 end
    assert_eq("eco 4.x: no global, loaded via require('eco')", marker4, Mqtt._load_eco())
    package.preload["eco"] = nil
    package.loaded["eco"] = nil
end

-- ---------------------------------------------------------------------------
print("=== connect options ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c = w.last()
    assert_eq("IP host: passed straight through, no DNS query", 0, #w.dns_calls)
    assert_eq("IP host: ipaddr", "10.0.0.1", c.opts.ipaddr)
    assert_eq("IP host: server_name defaults to the host", "10.0.0.1", c.opts.server_name)
    assert_true("TLS enabled", c.opts.ssl)
    assert_eq("CA passed", "/ca.crt", c.opts.ca)
    assert_eq("client cert passed", "/client.crt", c.opts.cert)
    assert_eq("client key passed", "/client.key", c.opts.key)
    assert_eq("client id", "dev1", c.opts.id)
    assert_eq("username", "dev1", c.opts.username)
    assert_eq("password", "secret", c.opts.password)
    assert_eq("no LWT/will is ever sent (the controller rejects it)", nil, c.opts.will)
    assert_eq("clean_session defaults to true", true, c.opts.clean_session)
    assert_eq("keepalive defaults to 30", 30, c.opts.keepalive)
end

do
    local w = new_world(false)
    w.dns_records["ctrl.example/1"] = { { address = "192.0.2.7", type = 1 } }
    local m = new_module(w, { host = "ctrl.example", server_name = nil })
    m:start()
    local c = w.last()
    assert_eq("hostname: resolved via DNS", "192.0.2.7", c.opts.ipaddr)
    assert_eq("hostname: server_name is the hostname (SNI + verification on eco 4.x)", "ctrl.example", c.opts.server_name)
    assert_eq("hostname: queried the A record first", 1, w.dns_calls[1].type)
end

do
    local w = new_world(false)
    w.dns_records["v6.example/28"] = { { address = "2001:db8::1", type = 28 } }
    local m = new_module(w, { host = "v6.example" })
    m:start()
    assert_eq("hostname without an A record falls back to AAAA", "2001:db8::1", w.last().opts.ipaddr)
end

do
    local w = new_world(false)
    local m = new_module(w, { server_name = "explicit.example", clean_session = false, keepalive = 60 })
    m:start()
    assert_eq("explicit server_name wins", "explicit.example", w.last().opts.server_name)
    assert_eq("clean_session can be disabled", false, w.last().opts.clean_session)
    assert_eq("keepalive override", 60, w.last().opts.keepalive)
end

-- ---------------------------------------------------------------------------
print("=== resolve failures + reconnect backoff ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w, { host = "nowhere.example" })
    m:start()
    w.advance(40)
    assert_eq("unresolvable host never creates an mqtt client", 0, #w.clients)
    assert_true("resolve failure is logged", log_has(w, "resolve failed"))
    assert_true("DNS is retried on every attempt", #w.dns_calls >= 8)
    assert_true("backoff 1s", log_has(w, "reconnecting in 1s"))
    assert_true("backoff 2s", log_has(w, "reconnecting in 2s"))
    assert_true("backoff 4s", log_has(w, "reconnecting in 4s"))
    assert_true("backoff 8s", log_has(w, "reconnecting in 8s"))
    assert_eq("not stuck: resolve failures clear the connect timer", false, m.connecting_since ~= nil)
end

do
    -- every attempt dies immediately: waits between attempts must be 1,2,4,8,16,30,30...
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local expected = { 1, 2, 4, 8, 16, 30, 30, 30 }
    for i, want in ipairs(expected) do
        w.last():_die("network: refused")
        local waited = w.advance_to_next_client(40)
        assert_true(string.format("wait before attempt %d is %ds (was %.2fs)", i + 1, want, waited),
            math.abs(waited - want) <= 0.5)
    end
    assert_true("backoff is capped at 30s", log_has(w, "reconnecting in 30s"))
    assert_eq("backoff never exceeds 30s", false, log_has(w, "reconnecting in 60s"))
    assert_eq("no spurious stuck event while attempts keep failing fast", nil, w.stuck)
end

do
    -- successful connection resets the backoff
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    w.last():_die("x"); w.advance(1.25)         -- wait 1s
    w.last():_die("x"); w.advance(2.25)         -- wait 2s
    w.last():_die("x"); w.advance(4.25)         -- wait 4s
    local c = w.last()
    c:_connack(0)
    w.logs = {}
    c:_die("closed")
    w.advance(0.5)
    assert_true("after a successful connection the next backoff is 1s again", log_has(w, "reconnecting in 1s"))
end

do
    -- a refused CONNECT (e.g. bad credentials) is not a successful connection
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    w.last():_connack(5)
    assert_true("refusal is logged", log_has(w, "connect refused: reason-5"))
    assert_eq("refused: not connected", false, m:is_connected())
    w.last():_die("closed")
    w.advance(0.5)
    assert_true("refused connect still backs off", log_has(w, "reconnecting in 1s"))
end

-- ---------------------------------------------------------------------------
print("=== connected state, subscriptions, messages ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local got_connect, got = 0, {}
    local m = new_module(w, {
        on_connect = function() got_connect = got_connect + 1 end,
        on_message = function(topic, payload) got[#got + 1] = topic .. "=" .. payload end,
    })
    m:subscribe("openwrt/dev1/rx/task", 1)
    m:subscribe("openwrt/dev1/rx/config", 1)
    m:start()
    local c1 = w.last()
    assert_eq("not connected before CONNACK", false, m:is_connected())
    c1:_connack(0)
    assert_true("connected after CONNACK", m:is_connected())
    assert_eq("both subscriptions applied on connect", 2, #c1.subscribed)
    assert_eq("subscription qos kept", 1, c1.subscribed[1][2])
    assert_eq("on_connect called once", 1, got_connect)
    c1.handlers.publish({ topic = "openwrt/dev1/rx/task", payload = "hello" })
    assert_eq("incoming message passed to on_message", "openwrt/dev1/rx/task=hello", got[1])

    m:subscribe("openwrt/dev1/rx/late", 0)
    assert_eq("subscribe while connected applies immediately", 3, #c1.subscribed)

    c1:_die("closed")
    w.advance(1.5)
    assert_eq("disconnect detected", false, m:is_connected())
    local c2 = w.last()
    assert_true("reconnected with a fresh client", c2 ~= c1)
    c2:_connack(0)
    assert_eq("all three subscriptions re-applied after reconnect", 3, #c2.subscribed)
    assert_eq("on_connect called again", 2, got_connect)
end

-- ---------------------------------------------------------------------------
print("=== offline queue ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w)
    m:start()   -- not connected yet
    local ok1, how1 = m:publish("t/one", "1", 1)
    local ok2, how2 = m:publish("t/two", "2", 1)
    local ok3, how3 = m:publish("t/qos0", "x", 0)
    local ok4, how4 = m:publish("t/hb", "x", 1, { ephemeral = true })
    assert_true("QoS1 while offline is accepted", ok1)
    assert_eq("QoS1 while offline is queued", "queued", how1)
    assert_eq("second QoS1 queued", "queued", how2)
    assert_eq("QoS0 while offline is dropped", false, ok3)
    assert_eq("QoS0 drop reason", "offline", how3)
    assert_eq("ephemeral QoS1 while offline is dropped", false, ok4)
    assert_eq("only the two durable messages are queued", 2, m:stats().queued)

    local acked = {}
    m:publish("t/three", "3", 1, { on_acked = function() acked[#acked + 1] = "three" end })
    local c = w.last()
    c:_connack(0)
    assert_eq("queue flushed in order on connect", "t/one,t/two,t/three", c:topics())
    assert_eq("queue is empty after the flush", 0, m:stats().queued)
    assert_eq("queued bytes back to zero", 0, m:stats().queued_bytes)
    assert_eq("on_acked is not called before the ack", 0, #acked)
    c:_ack_all()
    w.advance(1)
    assert_eq("on_acked called once the broker acked the flushed message", "three", acked[1])
    assert_eq("on_acked called exactly once", 1, #acked)
end

do
    -- eco 4.x publish() returns nil (not false) on failure; a write failure on a "connected" client queues
    local w = new_world(nil)
    local m = new_module(w)
    m:start()
    local c = w.last()
    c:_connack(0)
    c.up = false   -- the write fails (link just died), before we noticed the disconnect
    local ok, how = m:publish("t/x", "1", 1)
    assert_true("failed write of a QoS1 message is queued, not lost (nil failure value)", ok)
    assert_eq("... as queued", "queued", how)
    local ok0 = m:publish("t/y", "1", 0)
    assert_eq("failed QoS0 write is dropped (nil failure value)", false, ok0)
end

do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c = w.last()
    c:_connack(0)
    local acked = 0
    local ok, how = m:publish("t/q0", "x", 0, { on_acked = function() acked = acked + 1 end })
    assert_eq("QoS0 while connected: sent", "sent", how)
    assert_eq("QoS0 has no ack: on_acked fires right after the write", 1, acked)
end

-- ---------------------------------------------------------------------------
print("=== queue limits ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    for i = 1, Mqtt.MAX_OUTBOX_MESSAGES + 5 do m:publish("t/" .. i, "x", 1) end
    local s = m:stats()
    assert_eq("message-count cap holds", Mqtt.MAX_OUTBOX_MESSAGES, s.queued)
    assert_eq("5 over the cap were dropped", 5, s.dropped)
    local c = w.last()
    c:_connack(0)
    assert_eq("the OLDEST were dropped (first flushed is #6)", "t/6", c.published[1].topic)
    assert_eq("the newest survived", "t/" .. (Mqtt.MAX_OUTBOX_MESSAGES + 5), c.published[#c.published].topic)
end

do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local chunk = string.rep("a", 40 * 1024)
    for i = 1, 10 do m:publish("t/" .. i, chunk, 1) end
    local s = m:stats()
    assert_true("byte budget holds", s.queued_bytes <= Mqtt.MAX_OUTBOX_BYTES)
    assert_true("byte budget is actually used (more than one message fits)", s.queued > 1)
    assert_true("some messages were dropped for bytes", s.dropped > 0)
    local c = w.last()
    c:_connack(0)
    assert_eq("newest message survived the byte trim", "t/10", c.published[#c.published].topic)
end

do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local ok, why = m:publish("t/huge", string.rep("a", Mqtt.MAX_OUTBOX_BYTES + 1), 1)
    assert_eq("a single message above the byte budget is refused", false, ok)
    assert_eq("... with a reason", "too large", why)
    assert_eq("nothing queued", 0, m:stats().queued)
end

do
    -- limit overrides (what MAX_* constants default to can be changed per instance)
    local w = new_world(false)
    local m = new_module(w, { max_outbox_messages = 3 })
    m:start()
    for i = 1, 5 do m:publish("t/" .. i, "x", 1) end
    assert_eq("max_outbox_messages override", 3, m:stats().queued)
end

do
    -- set_limits (the agent's low-memory profile): shrinks the outbox right away, oldest dropped first
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    for i = 1, 10 do m:publish("t/" .. i, string.rep("x", 100), 1) end
    m:set_limits(4, 100000)
    assert_eq("set_limits trims to the new message limit at once", 4, m:stats().queued)
    assert_eq("... dropping the oldest", 6, m:stats().dropped)
    m:set_limits(100, 250)
    assert_eq("set_limits trims to the new byte limit at once", 2, m:stats().queued)
    m:set_limits(Mqtt.MAX_OUTBOX_MESSAGES, Mqtt.MAX_OUTBOX_BYTES)
    for i = 11, 20 do m:publish("t/" .. i, "x", 1) end
    assert_eq("raised limits take effect for new messages", 12, m:stats().queued)
end

-- ---------------------------------------------------------------------------
print("=== in-flight tracking, requeue, ack ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c1 = w.last()
    c1:_connack(0)
    m:publish("t/A", "a", 1)
    m:publish("t/B", "b", 1)
    m:publish("t/E", "e", 1, { ephemeral = true })
    assert_eq("three QoS1 messages in flight", 3, m:stats().inflight)
    c1:_die("closed")
    w.advance(0.5)
    local s = m:stats()
    assert_eq("unacked durable messages go back to the queue", 2, s.queued)
    assert_eq("ephemeral ones are dropped", 0, s.inflight)
    w.advance(1.5)
    local c2 = w.last()
    c2:_connack(0)
    assert_eq("requeued messages are re-sent in original order after reconnect", "t/A,t/B", c2:topics())
end

do
    -- requeue honours the message cap too (the prototype skipped it here)
    local w = new_world(false)
    local m = new_module(w, { max_outbox_messages = 3 })
    m:start()
    local c1 = w.last()
    c1:_connack(0)
    for i = 1, 5 do m:publish("t/" .. i, "x", 1) end
    c1:_die("closed")
    w.advance(0.5)
    assert_eq("requeue is capped at the message limit", 3, m:stats().queued)
    assert_eq("requeue dropped the oldest two", 2, m:stats().dropped)
    w.advance(1.5)
    local c2 = w.last()
    c2:_connack(0)
    assert_eq("the newest three survived the requeue", "t/3,t/4,t/5", c2:topics())
end

do
    -- ack tracking: acks arrive in order, on_acked fires per message
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c = w.last()
    c:_connack(0)
    local acked = {}
    for _, name in ipairs({ "x", "y", "z" }) do
        m:publish("t/" .. name, name, 1, { on_acked = function() acked[#acked + 1] = name end })
    end
    c:_ack(2)
    w.advance(0.5)
    assert_eq("two acked -> two callbacks", 2, #acked)
    assert_eq("oldest first", "x", acked[1])
    assert_eq("second oldest", "y", acked[2])
    assert_eq("one still in flight", 1, m:stats().inflight)
    c:_ack(1)
    w.advance(0.5)
    assert_eq("last one acked", "z", acked[3])
    assert_eq("nothing in flight", 0, m:stats().inflight)
end

do
    -- eco internal missing: fall back to "acked after ACK_FALLBACK_SEC", and say so once
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c = w.last()
    c:_connack(0)
    c.wait_for_puback = nil
    local acked = 0
    m:publish("t/a", "a", 1, { on_acked = function() acked = acked + 1 end })
    m:publish("t/b", "b", 1, { on_acked = function() acked = acked + 1 end })
    w.advance(Mqtt.ACK_FALLBACK_SEC - 1)
    assert_eq("fallback: not acked before the fallback delay", 0, acked)
    w.advance(2)
    assert_eq("fallback: acked after the fallback delay", 2, acked)
    assert_eq("fallback warning logged exactly once", 1, log_count(w, "wait_for_puback unavailable"))
end

-- ---------------------------------------------------------------------------
print("=== liveness: ack timeout ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c1 = w.last()
    c1:_connack(0)
    m:publish("t/important", "x", 1)
    w.advance(Mqtt.ACK_TIMEOUT_SEC - 1)
    assert_eq("before the timeout the link is still considered alive", false, c1.closed_by_module)
    w.advance(3)
    assert_true("no PUBACK within ACK_TIMEOUT_SEC: connection closed by the module", c1.closed_by_module)
    assert_true("dead link is logged", log_has(w, "link considered dead"))
    w.advance(2)
    local c2 = w.last()
    assert_true("a new connection attempt follows", c2 ~= c1)
    c2:_connack(0)
    assert_eq("the unacked message is re-sent on the new connection", "t/important", c2.published[1].topic)
end

do
    -- an acked heartbeat keeps the link alive indefinitely
    local w = new_world(false)
    local m = new_module(w, { heartbeat = { topic = "t/hb", interval = 5, payload = function() return "{}" end } })
    m:start()
    local c = w.last()
    c:_connack(0)
    for _ = 1, 60 do
        w.advance(1)
        c:_ack_all()         -- the broker acks each heartbeat promptly
    end
    assert_eq("an acked heartbeat never trips the dead-link watchdog", false, c.closed_by_module)
    assert_true("heartbeats were sent", #c.published >= 10)
end

do
    -- heartbeat the broker never acks (silently dead link) is detected
    local w = new_world(false)
    local m = new_module(w, { heartbeat = { topic = "t/hb", interval = 5, payload = function() return "{}" end } })
    m:start()
    local c = w.last()
    c:_connack(0)
    w.advance(Mqtt.ACK_TIMEOUT_SEC + 5)
    assert_true("an unacked heartbeat marks the link dead", c.closed_by_module)
end

-- ---------------------------------------------------------------------------
print("=== heartbeat ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local n = 0
    local m = new_module(w, { heartbeat = { topic = "t/hb", interval = 10, payload = function() n = n + 1; return "hb" .. n end } })
    m:start()
    w.advance(5)
    assert_eq("no heartbeat while not connected", 0, n)
    local c1 = w.last()
    c1:_connack(0)
    w.advance(1.5)
    assert_eq("first heartbeat right after connect", 1, #c1.published)
    assert_eq("heartbeat is QoS1", 1, c1.published[1].qos)
    assert_eq("heartbeat payload from the callback", "hb1", c1.published[1].payload)
    c1:_ack_all()
    w.advance(10)
    assert_eq("next heartbeat after the interval", 2, #c1.published)
    c1:_die("closed")
    w.advance(5)
    local c2 = w.last()
    c2:_connack(0)
    w.advance(1.5)
    assert_eq("immediate heartbeat after a reconnect", 1, #c2.published)
    assert_eq("heartbeats are never queued while offline (only the live ones were sent)", 3, n)
end

do
    local w = new_world(false)
    local m = new_module(w, { heartbeat = { topic = "t/hb", interval = 5, payload = function() return nil end } })
    m:start()
    local c = w.last()
    c:_connack(0)
    w.advance(20)
    assert_eq("a nil payload skips the heartbeat", 0, #c.published)
end

do
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    assert_true("running without a heartbeat is called out in the log", log_has(w, "no heartbeat configured"))
end

-- ---------------------------------------------------------------------------
print("=== stuck connect watchdog ===")
-- ---------------------------------------------------------------------------
do
    local w = new_world(false)
    local stuck = 0
    local m = new_module(w, { on_stuck = function() stuck = stuck + 1 end })
    m:start()   -- the fake client never reports CONACK: eco 4.x's blocked ssl.connect()
    w.advance(Mqtt.CONNECT_LIMIT_SEC - 2)
    assert_eq("an attempt younger than CONNECT_LIMIT_SEC is not stuck", 0, stuck)
    w.advance(6)
    assert_eq("an attempt older than CONNECT_LIMIT_SEC triggers on_stuck", 1, stuck)
    assert_true("stuck is logged", log_has(w, "STUCK"))
end

do
    local w = new_world(false)
    local stuck = 0
    local m = new_module(w, { on_stuck = function() stuck = stuck + 1 end })
    m:start()
    w.last():_connack(0)
    w.advance(Mqtt.CONNECT_LIMIT_SEC * 3)
    assert_eq("an established connection is never reported stuck", 0, stuck)
end

do
    local w = new_world(false)
    local stuck = 0
    local m = new_module(w, { connect_limit_sec = 10, on_stuck = function() stuck = stuck + 1 end })
    m:start()
    w.advance(14)
    assert_eq("connect_limit_sec override", 1, stuck)
end

-- ---------------------------------------------------------------------------
print("=== errors must not end the long-running tasks ===")
-- ---------------------------------------------------------------------------
do
    -- eco RAISING during a connect attempt (not returning an error) must not kill the reconnect loop
    local w = new_world(false)
    local m = new_module(w)
    local real_new = w.mqtt.new
    local raised = false
    w.mqtt.new = function(opts)
        if not raised then raised = true; error("ssl context: could not load /etc/controller-agent/certs/ca.crt") end
        return real_new(opts)
    end
    m:start()
    assert_true("the failure is logged, naming what failed", log_has(w, "connection attempt failed"))
    assert_eq("not connected after the failed attempt", false, m:is_connected())
    assert_eq("not stuck: the connect timer was reset", nil, m.connecting_since)
    w.advance_to_next_client(5)
    assert_eq("the reconnect loop survived and made the next attempt", 1, #w.clients)
    w.last():_connack(0)
    assert_true("... which connected", m:is_connected())
end

do
    -- unacked messages must survive an attempt that raised after they were sent
    local w = new_world(false)
    local m = new_module(w)
    m:start()
    local c = w.last()
    c:_connack(0)
    m:publish("t/keep", "x", 1)
    c.run = nil
    c:_die("closed")           -- normal disconnect, then the NEXT attempt raises
    local real_new = w.mqtt.new
    w.mqtt.new = function(opts) w.mqtt.new = real_new; error("boom") end
    w.advance(1.5)
    assert_true("failed attempt after a disconnect is logged", log_has(w, "connection attempt failed"))
    assert_eq("the unacked message is still queued for the next successful connection", 1, m:stats().queued)
end

do
    -- a heartbeat callback that raises (e.g. a ubus error) must not stop the heartbeat
    local w = new_world(false)
    local calls = 0
    local m = new_module(w, { heartbeat = { topic = "t/hb", interval = 5, payload = function()
        calls = calls + 1
        if calls == 1 then error("ubus: connection lost") end
        return "ok"
    end } })
    m:start()
    local c = w.last()
    c:_connack(0)
    w.advance(1.5)
    assert_true("the failing heartbeat callback is logged", log_has(w, "heartbeat failed"))
    c:_ack_all()
    w.advance(6)
    assert_true("the heartbeat task survived and sends the next one", calls >= 2 and #c.published >= 1)
end

do
    -- an on_stuck callback that raises must not end the watchdog
    local w = new_world(false)
    local m = new_module(w, { connect_limit_sec = 5, on_stuck = function() error("exit failed") end })
    m:start()
    w.advance(8)
    assert_true("a raising on_stuck is logged", log_has(w, "on_stuck failed"))
    w.advance(10)
    assert_true("the watchdog keeps running afterwards (second report is attempted)", log_count(w, "STUCK") >= 1)
end

-- ---------------------------------------------------------------------------
print(string.format("\n%s=== Test Results: %d Passed, %d Failed ===%s",
    tests_failed == 0 and COLOR_GREEN or COLOR_RED, tests_passed, tests_failed, COLOR_RESET))
os.exit(tests_failed == 0 and 0 or 1)
