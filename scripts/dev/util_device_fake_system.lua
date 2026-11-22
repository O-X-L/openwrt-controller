-- Run by scripts/dev/run_dev_device.sh inside the dev device container
-- (`eco /opt/dev/fake_system.lua &`, after onboarding has installed lua-eco).
-- That container runs only ubusd; on a real device procd registers the
-- "system" ubus object, which the agent needs for its heartbeat
-- (`system info`) and the controller for the hardware model
-- (`system board`). Without it no heartbeat is ever sent and the device
-- stays unmanaged. This registers a stand-in with the same reply shapes as
-- procd (memory is "memory", not "mem") backed by /proc.
--
-- The reported model is $DEV_DEVICE_MODEL (see run_dev_device.sh).
local eco = require 'eco'
local ubus = require 'eco.ubus'

local function read(path)
    local f = io.open(path, 'r')
    if not f then return '' end
    local s = f:read('a')
    f:close()
    return s
end

local function meminfo()
    local kb = {}
    for k, v in read('/proc/meminfo'):gmatch('(%w+):%s+(%d+) kB') do kb[k] = tonumber(v) * 1024 end
    return {
        total = kb.MemTotal or 0,
        free = kb.MemFree or 0,
        shared = kb.Shmem or 0,
        buffered = kb.Buffers or 0,
        available = kb.MemAvailable or 0,
        cached = kb.Cached or 0
    }
end

local con = assert(ubus.connect())

local ok, err = con:add('system', {
    info = {
        function(req)
            local up = tonumber(read('/proc/uptime'):match('^(%d+)')) or 0
            local l1, l5, l15 = read('/proc/loadavg'):match('^(%S+) (%S+) (%S+)')
            con:reply(req, {
                uptime = up,
                localtime = os.time(),
                load = { math.floor((tonumber(l1) or 0) * 65536), math.floor((tonumber(l5) or 0) * 65536), math.floor((tonumber(l15) or 0) * 65536) },
                memory = meminfo()
            })
        end
    },
    board = {
        function(req)
            con:reply(req, {
                kernel = '6.12.0',
                hostname = 'OpenWrt',
                system = 'dev-container',
                model = os.getenv('DEV_DEVICE_MODEL') or 'OWRT-Controller Test AP (DSA, 1 NIC)',
                board_name = 'dev,container',
                release = { version = os.getenv('DEV_DEVICE_FIRMWARE') or '25.12.6' }
            })
        end
    }
})
if not ok then
    io.stderr:write('fake system object: ' .. tostring(err) .. '\n')
    os.exit(1)
end

eco.run(function()
    while true do eco.sleep(3600) end
end)
