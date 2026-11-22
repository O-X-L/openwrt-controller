-- Minimal agent stand-in for scripts/dev/test_integration_device_network.sh. Uses ONLY the
-- controller-agent-mqtt abstraction (never lua-eco directly), so the same simulator
-- exercises whichever lua-eco version the OpenWrt release under test ships.
--
-- usage: eco agent_sim.lua <ids-dir> <host> <port> [lifetime-seconds, 0 = forever]
-- env:   REPLY_DELAY  seconds between receiving a task and answering it (default 6) -
--                     the "network is being reconfigured" window the test cuts the link in
--        SOAK=1       soak mode (scenario "soak"): publishes QoS1 messages every SOAK_INTERVAL seconds
--                     (default 0.05), alternating in 20 s windows between tiny messages (100-300 B: the
--                     queue's MESSAGE cap binds) and large ones (4-16 KB: its BYTE cap binds) - queued while
--                     offline, so both caps get hit - and logs a STATS line every 5 s:
--                     rss_kb (process), lua_kb (live Lua heap after a full GC), queued, bytes, dropped
--
-- Every log line is "[+NNs] message" (seconds since start) so the test can grep it.
package.path = '/mod/?.lua;' .. package.path
local eco = rawget(_G, 'eco') or require 'eco'
local cjson = require 'cjson'
local Agent = require 'controller-agent-mqtt'

local dir, host, port, lifetime = arg[1], arg[2], tonumber(arg[3]), tonumber(arg[4] or 0)
local _, cid, ckey = io.open(dir .. '/ids.tsv'):read('l'):match('^(%S+)\t(%S+)\t(%S+)')
local P = 'openwrt/' .. cid
local t0 = os.time()
local function log(m) print(string.format('[+%02ds] %s', os.time() - t0, m)); io.stdout:flush() end

local a
a = Agent.new({
  host = host, port = port,   -- server_name defaults to host inside the module
  ca = dir .. '/ca.crt', cert = dir .. '/client.crt', key = dir .. '/client.key',
  client_id = cid, username = cid, password = ckey, keepalive = 10, log = log,
  -- QoS1 + ephemeral, owned by the module: its PUBACK is the dead-link signal
  heartbeat = { topic = P .. '/tx/heartbeat', interval = 5, payload = function() return '{"type":"heartbeat","uptime":1,"mem":{}}' end },
  on_message = function(topic, payload)
    log('RX ' .. topic:match('[^/]+$') .. ' ' .. payload:sub(1, 60))
    local t = cjson.decode(payload)
    eco.run(function()
      eco.sleep(tonumber(os.getenv('REPLY_DELAY') or 6))
      local ok, how = a:publish(P .. '/tx/task_response',
        cjson.encode({ id = t.id, trigger = 'end', result = 'reply', rc = 0 }), 1)
      log('task_response publish -> ' .. tostring(ok) .. ' ' .. tostring(how or 'sent'))
    end)
  end,
})
a:subscribe(P .. '/rx/task', 1)
a:start()

if os.getenv('SOAK') == '1' then
  local interval = tonumber(os.getenv('SOAK_INTERVAL') or 0.05)
  local function rss_kb()
    for l in io.lines('/proc/self/status') do
      local v = l:match('^VmRSS:%s+(%d+)')
      if v then return tonumber(v) end
    end
    return -1
  end
  log(string.format('LIMITS msgs=%d bytes=%d', Agent.MAX_OUTBOX_MESSAGES, Agent.MAX_OUTBOX_BYTES))
  eco.run(function()   -- message generator: valid heartbeats padded to a random size
    while true do
      eco.sleep(interval)
      local small_window = (math.floor((os.time() - t0) / 20) % 2) == 0
      local size = small_window and math.random(100, 300) or math.random(4000, 16000)
      a:publish(P .. '/tx/heartbeat', cjson.encode({ type = 'heartbeat', uptime = 1, mem = { total = 1 }, pad = string.rep('x', size) }), 1)
    end
  end)
  eco.run(function()   -- stats
    while true do
      eco.sleep(5)
      collectgarbage(); collectgarbage()
      local st = a:stats()
      log(string.format('STATS rss_kb=%d lua_kb=%d queued=%d bytes=%d dropped=%d connected=%s',
        rss_kb(), math.floor(collectgarbage('count')), st.queued, st.queued_bytes, st.dropped, tostring(st.connected)))
    end
  end)
end

if lifetime > 0 then
  eco.run(function() eco.sleep(lifetime); log('exit'); os.exit(0) end)
end
