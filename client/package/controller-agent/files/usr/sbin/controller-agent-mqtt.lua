-- Documentation: docs_dev/client/mqtt-module.md
local M = {}

M.MAX_OUTBOX_MESSAGES = 200
M.MAX_OUTBOX_BYTES    = 256 * 1024
M.ACK_TIMEOUT_SEC     = 15
M.CONNECT_LIMIT_SEC   = 30
M.ACK_FALLBACK_SEC    = 5
M.BACKOFF_SEC         = { 1, 2, 4, 8, 16, 30 }

local ACK_POLL_SEC = 0.5
local WATCHDOG_POLL_SEC = 2

function M._load_eco()
    return rawget(_G, "eco") or require("eco")
end

local function default_deps()
    return {
        eco = M._load_eco(),
        mqtt = require("eco.mqtt"),
        dns = require("eco.dns"),
        socket = require("eco.socket"),
        now = os.time,
    }
end

local Client = {}
Client.__index = Client

function M.new(opts, deps)
    assert(type(opts) == "table", "opts required")
    assert(opts.host and opts.port, "host and port required")
    deps = deps or default_deps()
    local self = setmetatable({
        o = opts,
        d = deps,
        subs = {},
        outbox = {},
        outbox_bytes = 0,
        inflight = {},
        connected = false,
        c = nil,
        connecting_since = nil,
        hb_due = true,
        dropped = 0,
        ack_tracking_warned = false,
    }, Client)
    self.max_msgs = opts.max_outbox_messages or M.MAX_OUTBOX_MESSAGES
    self.max_bytes = opts.max_outbox_bytes or M.MAX_OUTBOX_BYTES
    self.ack_timeout = opts.ack_timeout_sec or M.ACK_TIMEOUT_SEC
    self.connect_limit = opts.connect_limit_sec or M.CONNECT_LIMIT_SEC
    return self
end

function Client:log(msg)
    if self.o.log then self.o.log(msg) end
end

function Client:is_connected() return self.connected end

function Client:stats()
    return {
        connected = self.connected,
        queued = #self.outbox,
        queued_bytes = self.outbox_bytes,
        inflight = #self.inflight,
        dropped = self.dropped,
    }
end

function Client:subscribe(topic, qos)
    self.subs[#self.subs + 1] = { topic, qos or 1 }
    if self.connected and self.c then self.c:subscribe(topic, qos or 1) end
end

local function msg_size(m) return #m.topic + #m.payload end

function Client:trim_outbox()
    while #self.outbox > 0 and (#self.outbox > self.max_msgs or self.outbox_bytes > self.max_bytes) do
        local old = table.remove(self.outbox, 1)
        self.outbox_bytes = self.outbox_bytes - msg_size(old)
        self.dropped = self.dropped + 1
        self:log("outbox full - dropped oldest queued message for " .. old.topic)
    end
end

function Client:set_limits(max_msgs, max_bytes)
    self.max_msgs, self.max_bytes = max_msgs, max_bytes
    self:trim_outbox()
end

function Client:enqueue(m, at_front)
    if msg_size(m) > self.max_bytes then
        self.dropped = self.dropped + 1
        self:log("message for " .. m.topic .. " exceeds the outbox byte budget - dropped")
        return false
    end
    if at_front then table.insert(self.outbox, 1, m) else self.outbox[#self.outbox + 1] = m end
    self.outbox_bytes = self.outbox_bytes + msg_size(m)
    self:trim_outbox()
    return true
end

function Client:send(m)
    if not (self.connected and self.c) then return false end
    local ok = self.c:publish(m.topic, m.payload, m.qos)
    if not ok then return false end
    if m.qos > 0 then
        m.sent_at = self.d.now()
        self.inflight[#self.inflight + 1] = m
    elseif m.on_acked then
        m.on_acked()
    end
    return true
end

function Client:publish(topic, payload, qos, popts)
    popts = popts or {}
    local m = {
        topic = topic, payload = payload, qos = qos or 0,
        ephemeral = popts.ephemeral, on_acked = popts.on_acked,
    }
    if self:send(m) then return true, "sent" end
    if m.qos == 0 or m.ephemeral then return false, "offline" end
    if self:enqueue(m) then return true, "queued" end
    return false, "too large"
end

function Client:flush()
    while #self.outbox > 0 do
        local m = self.outbox[1]
        if not self:send(m) then return end
        table.remove(self.outbox, 1)
        self.outbox_bytes = self.outbox_bytes - msg_size(m)
        self:log("flushed queued message to " .. m.topic)
    end
end

local function table_size(t)
    local n = 0
    for _ in pairs(t) do n = n + 1 end
    return n
end

function Client:settle_acks(c)
    if #self.inflight == 0 then return end
    local pending = c.wait_for_puback
    local acked
    if type(pending) == "table" then
        acked = #self.inflight - table_size(pending)
    else
        if not self.ack_tracking_warned then
            self.ack_tracking_warned = true
            self:log("client.wait_for_puback unavailable - assuming QoS1 acked after " .. M.ACK_FALLBACK_SEC .. "s")
        end
        acked = 0
        while acked < #self.inflight and self.d.now() - self.inflight[acked + 1].sent_at >= M.ACK_FALLBACK_SEC do
            acked = acked + 1
        end
    end
    for _ = 1, math.max(acked, 0) do
        local m = table.remove(self.inflight, 1)
        if m.on_acked then m.on_acked() end
    end
end

function Client:requeue_inflight()
    local keep = {}
    for _, m in ipairs(self.inflight) do
        if not m.ephemeral then keep[#keep + 1] = m end
    end
    self.inflight = {}
    if #keep == 0 then return end
    self:log("requeueing " .. #keep .. " unacked message(s)")
    for i = #keep, 1, -1 do self:enqueue(keep[i], true) end
end

function Client:resolve(host)
    local socket, dns = self.d.socket, self.d.dns
    if socket.is_ipv4_address(host) or socket.is_ipv6_address(host) then return host end
    for _, rtype in ipairs({ dns.TYPE_A, dns.TYPE_AAAA }) do
        local r = dns.query(host, { type = rtype })
        if r and #r > 0 and r[1].address then return r[1].address end
    end
    return nil, "no A/AAAA record for " .. host
end

function Client:guard(what, fn, ...)
    local ok, err = pcall(fn, ...)
    if not ok then self:log(what .. " failed: " .. tostring(err)) end
    return ok, err
end

function Client:attempt()
    local o, eco = self.o, self.d.eco
    self.connecting_since = self.d.now()
    local ip, err = self:resolve(o.host)
    if not ip then
        self:log("resolve failed: " .. tostring(err))
        self.connecting_since = nil
        return false
    end

    local c = self.d.mqtt.new({
        ipaddr = ip, port = o.port, ssl = true, server_name = o.server_name or o.host,
        ca = o.ca, cert = o.cert, key = o.key,
        id = o.client_id, username = o.username, password = o.password,
        keepalive = o.keepalive or 30,
        clean_session = o.clean_session ~= false,
    })
    self.c = c
    local accepted = false

    c:on({
        conack = function(d)
            if d.rc ~= 0 then
                self:log("connect refused: " .. tostring(d.reason))
                return
            end
            accepted = true
            self.connected = true
            self.connecting_since = nil
            self.hb_due = true
            for _, s in ipairs(self.subs) do c:subscribe(s[1], s[2]) end
            self:log("connected to " .. ip .. " (queued=" .. #self.outbox .. ")")
            self:flush()
            if o.on_connect then o.on_connect() end
        end,
        publish = function(d)
            if o.on_message then o.on_message(d.topic, d.payload) end
        end,
        error = function(e) self:log("mqtt error: " .. tostring(e)) end,
    })

    eco.run(function()
        while self.c == c do
            eco.sleep(ACK_POLL_SEC)
            if self.c ~= c then return end
            self:guard("ack tracking", self.settle_acks, self, c)
            local oldest = self.inflight[1]
            if oldest and self.d.now() - oldest.sent_at > self.ack_timeout then
                self:log("no PUBACK for " .. self.ack_timeout .. "s - link considered dead, reconnecting")
                c:close()
                return
            end
        end
    end)

    c:run()

    self.connected = false
    self.connecting_since = nil
    self.c = nil
    self:requeue_inflight()
    self:log("disconnected")
    return accepted
end

function Client:start()
    local o, eco = self.o, self.d.eco

    eco.run(function()
        while true do
            eco.sleep(WATCHDOG_POLL_SEC)
            if self.connecting_since and self.d.now() - self.connecting_since > self.connect_limit then
                self:log("STUCK: connect attempt exceeded " .. self.connect_limit .. "s - giving up on this process")
                self.connecting_since = nil
                self:guard("on_stuck", o.on_stuck or function() os.exit(1) end)
            end
        end
    end)

    local hb = o.heartbeat
    if hb then
        eco.run(function()
            local last
            while true do
                if self.hb_due then last = nil; self.hb_due = false end
                if self.connected and (last == nil or self.d.now() - last >= hb.interval) then
                    self:guard("heartbeat", function()
                        local payload = hb.payload()
                        if payload then self:publish(hb.topic, payload, 1, { ephemeral = true }) end
                    end)
                    last = self.d.now()
                end
                eco.sleep(1)
            end
        end)
    else
        self:log("no heartbeat configured - dead-link detection relies on eco's keepalive (unreliable on eco 4.x)")
    end

    eco.run(function()
        local n = 0
        while true do
            local ok, accepted = self:guard("connection attempt", self.attempt, self)
            if not ok then
                accepted = false
                self.connected = false
                self.connecting_since = nil
                self.c = nil
                self:requeue_inflight()
            end
            n = accepted and 1 or math.min(n + 1, #M.BACKOFF_SEC)
            local wait = M.BACKOFF_SEC[n]
            self:log("reconnecting in " .. wait .. "s")
            eco.sleep(wait)
        end
    end)
end

return M
