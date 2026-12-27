#!/usr/bin/eco
-- Documentation: docs_dev/client/agent.md

local Mqtt = require("controller-agent-mqtt")
local json = require("controller-agent-json")

local eco = Mqtt._load_eco()
local sys = require("eco.sys")
local file = require("eco.file")
local ubus = require("eco.ubus")
local uci = require("eco.uci")

local MQTT_PREFIX = "openwrt/"
local TOPIC_RX_TASK = "/rx/task"
local TOPIC_TX_TASK_RESPONSE = "/tx/task_response"
local TOPIC_RX_CONFIG = "/rx/config"
local TOPIC_TX_CONFIG_RESPONSE = "/tx/config_response"
local TOPIC_RX_UPGRADE = "/rx/upgrade"
local TOPIC_TX_UPGRADE_RESPONSE = "/tx/upgrade_response"
local TOPIC_TX_HEARTBEAT = "/tx/heartbeat"
local TASK_DIR = "/etc/controller-agent/tasks/"
local BACKUP_DIR = "/etc/controller-agent/config_backup/"
local STAGING_DIR = "/etc/controller-agent/staging/"
local VERSION_FILE = "/usr/lib/controller-agent/version"
local BOOTSTRAP_VERSION_FILE = "/usr/lib/controller-agent-bootstrap/version"
local BOOTSTRAP_SCRIPT = "/usr/sbin/controller-agent-bootstrap.sh"
local COMMAND_TIMEOUT_SEC = 1800
local CONFIG_LOCK_DIR = "/tmp/agent_config_lock"
local CONFIG_LOCK_TIMEOUT_MIN = 60
local BACKUP_FLATTEN_CHAR = "%"
local HEARTBEAT_INTERVAL_SEC = 10
local TIMEOUT_RC = 124
local SIGKILL = 9
local MAX_CONCURRENT_GENERIC_TASKS = 3
local MAX_TASK_OUTPUT_BYTES = 64 * 1024
local SHELL_TIMEOUT_SEC = 60
local SHELL_MAX_OUTPUT_BYTES = 64 * 1024
local GC_PAUSE = 100
local GC_STEPMUL = 400
local GC_COLLECT_AFTER_BYTES = 16 * 1024
local LOWMEM_ENTER_KB = 16384
local LOWMEM_EXIT_KB = 24576
local MEMORY_CHECK_INTERVAL_SEC = 10
local UPGRADE_IMAGE_PATH = "/tmp/firmware-upgrade.bin"
local RAM_SAFETY_MARGIN_KB = 8192
local UPGRADE_PREFLIGHT_TIMEOUT_SEC = 120
local LIMITS = {
    normal = { concurrency = MAX_CONCURRENT_GENERIC_TASKS, max_output_bytes = MAX_TASK_OUTPUT_BYTES,
               outbox_msgs = 200, outbox_bytes = 256 * 1024, gc_every_task = false },
    low = { concurrency = 1, max_output_bytes = 16 * 1024,
            outbox_msgs = 50, outbox_bytes = 64 * 1024, gc_every_task = true },
}

local mqtt
local ubus_conn
local client_id
local configured_max_output
local profile = "normal"
local lowmem_enter_kb = LOWMEM_ENTER_KB
local lowmem_exit_kb = LOWMEM_EXIT_KB
local command_timeout_sec = COMMAND_TIMEOUT_SEC
local debug_logging = false
local package_version
local firmware_version
local bootstrap_version

local function configure_gc()
    collectgarbage("incremental", GC_PAUSE, GC_STEPMUL)
end

local function full_gc()
    collectgarbage("collect")
end

local function output_limit()
    return configured_max_output or LIMITS[profile].max_output_bytes
end

local function mqtt_publish_wrapper(topic, payload, popts)
    if debug_logging then print("Sending on topic [" .. topic .. "]: " .. payload) end
    return mqtt:publish(MQTT_PREFIX .. client_id .. topic, payload, 1, popts)
end

local function table_contains(tbl, val)
    if not tbl then return false end
    for _, v in ipairs(tbl) do
        if v == val then return true end
    end
    return false
end

local function file_exists(path)
    local f = io.open(path, "r")
    if f then
        f:close()
        return true
    end
    return false
end

local function shq(s)
    return "'" .. tostring(s):gsub("'", "'\\''") .. "'"
end

local function exit_code(status)
    if not status then return 1 end
    if status.exited then return status.status end
    return 128 + (status.status or 0)
end

local function new_tmp_path()
    local path
    repeat
        path = string.format("/tmp/agent-%08x%08x", math.random(0, 0xffffffff), math.random(0, 0xffffffff))
    until not file_exists(path)
    return path
end

local function shell(cmd, timeout)
    timeout = timeout or SHELL_TIMEOUT_SEC
    local out_file = new_tmp_path() .. ".sh"
    local p = sys.exec("/bin/sh", "-c", "exec >" .. shq(out_file) .. " 2>&1; " .. cmd)
    if not p then return 127, "" end
    local _, status = p:wait(timeout)
    p:close()
    local out = ""
    local f = io.open(out_file, "r")
    if f then
        out = f:read(SHELL_MAX_OUTPUT_BYTES) or ""
        f:close()
        os.remove(out_file)
    end
    return exit_code(status), out
end

local function read_file(path)
    local f = io.open(path, "rb")
    if not f then return nil end
    local content = f:read("a")
    f:close()
    return content
end

local function write_file(path, content)
    local f = io.open(path, "wb")
    if not f then return false end
    local ok = f:write(content)
    f:close()
    return ok ~= nil
end

local function file_size(path)
    local f = io.open(path, "rb")
    if not f then return 0 end
    local size = f:seek("end")
    f:close()
    return size
end

local function trim(s)
    local first = s:find("%S")
    if not first then return "" end
    local last = #s
    while last > first and s:find("^%s", last) do last = last - 1 end
    return s:sub(first, last)
end

local function read_package_version(path)
    local content = read_file(path)
    if not content then return nil end
    content = trim(content)
    if content == "" then return nil end
    return content
end

local function read_rss_anon_kb(status_path)
    local f = io.open(status_path or "/proc/self/status", "r")
    if not f then return nil end
    local content = f:read("*a")
    f:close()
    return tonumber(content:match("RssAnon:%s*(%d+)"))
end

local function read_mem_available_kb(meminfo_path)
    local f = io.open(meminfo_path or "/proc/meminfo", "r")
    if not f then return nil end
    local content = f:read("*a")
    f:close()
    return tonumber(content:match("MemAvailable:%s*(%d+)"))
end

local function truncate_output(s, limit)
    limit = limit or output_limit()
    if #s <= limit then return s, nil end
    local cut, back = limit, 0
    while back < 3 and cut > 0 and (s:byte(cut + 1) & 0xC0) == 0x80 do
        cut = cut - 1
        back = back + 1
    end
    return s:sub(1, cut), #s
end

local function list(t)
    if t and next(t) ~= nil then return t end
    return nil
end

local function register_task(prefix, task_id, payload_str)
    local task_file = TASK_DIR .. prefix .. "_" .. task_id
    local tf = io.open(task_file, "w")
    if tf then
        tf:write(payload_str)
        tf:close()
    end
end

local function unregister_task(prefix, task_id)
    os.remove(TASK_DIR .. prefix .. "_" .. task_id)
end

local pending_end_files = {}

local function end_event_file(kind, task_id)
    return "end_" .. kind .. "_" .. task_id
end

local function publish_end_event(topic, kind, task_id, payload, persist)
    if not persist then
        return mqtt_publish_wrapper(topic, payload)
    end
    local name = end_event_file(kind, task_id)
    local ef = io.open(TASK_DIR .. name, "w")
    if ef then
        ef:write(topic, "\n", payload)
        ef:close()
        pending_end_files[name] = true
    end
    return mqtt_publish_wrapper(topic, payload, {
        on_acked = function()
            os.remove(TASK_DIR .. name)
            pending_end_files[name] = nil
        end,
    })
end

local function release_config_lock()
    os.remove(CONFIG_LOCK_DIR)
end

local function config_lock_age_sec()
    local st = file.stat(CONFIG_LOCK_DIR)
    return st and os.time() - st.mtime
end

local function config_lock_exists()
    return config_lock_age_sec() ~= nil
end

local function acquire_config_lock()
    if (config_lock_age_sec() or 0) > CONFIG_LOCK_TIMEOUT_MIN * 60 then
        print(string.format("Found orphaned/stale config lock older than %d minutes. Cleaning up.", CONFIG_LOCK_TIMEOUT_MIN))
        release_config_lock()
    end
    return file.mkdir(CONFIG_LOCK_DIR) == true
end

local function list_dir(dir)
    local names = {}
    if file.stat(dir) then
        for name in file.dir(dir) do names[#names + 1] = name end
    end
    return names
end

local function process_pid(p)
    if type(p.pid) == "function" then return p:pid() end
    return p.pid
end

local function run_command(cmd_str)
    local out_file = new_tmp_path() .. ".out"
    local p = sys.exec("/bin/sh", "-c", "exec >>" .. shq(out_file) .. " 2>&1\n" .. cmd_str)
    if not p then return "", 127, nil end

    local limit = output_limit()
    local cap = limit + 1
    local head, dropped = nil, 0
    local started = os.time()
    local rc, timed_out
    while not rc do
        local pid, status = p:wait(1)
        if pid then
            rc = exit_code(status)
        elseif os.time() - started >= command_timeout_sec then
            sys.kill(process_pid(p), SIGKILL)
            p:wait(5)
            rc, timed_out = TIMEOUT_RC, true
        else
            local size = file_size(out_file)
            if size > cap then
                if not head then
                    local f = io.open(out_file, "rb")
                    head = f and f:read(cap) or ""
                    if f then f:close() end
                end
                dropped = dropped + size
                local f = io.open(out_file, "w")
                if f then f:close() end
            end
        end
    end
    p:close()

    local size = file_size(out_file) + dropped
    local output = head
    if not output then
        local f_out = io.open(out_file, "rb")
        output = f_out and f_out:read(cap) or ""
        if f_out then f_out:close() end
    end
    os.remove(out_file)
    local original_size = size > limit and size or nil

    output = trim(output)
    if original_size then
        output = truncate_output(output, limit)
    end
    if timed_out then
        output = output .. string.format("\n[AGENT TIMEOUT: Command exceeded %d seconds limit]", command_timeout_sec)
    end
    return output, rc, original_size
end

local function rewrite_apk_world(world, new_entry)
    local lines = {}
    local replaced = false
    if world then
        for line in (world .. "\n"):gmatch("(.-)\n") do
            if line == "controller-agent" or line:match("^controller%-agent~") then
                table.insert(lines, new_entry)
                replaced = true
            elseif line ~= "" then
                table.insert(lines, line)
            end
        end
    end
    if not replaced then
        table.insert(lines, new_entry)
    end
    return table.concat(lines, "\n") .. "\n"
end

local function handle_apk_pin(payload_str)
    local data = json.decode(payload_str)
    if not data or not data.id or not data.compat then
        print("Invalid apk-pin task payload format received.")
        return
    end

    local task_id = data.id
    local new_entry = "controller-agent~" .. tostring(data.compat)

    mqtt_publish_wrapper(TOPIC_TX_TASK_RESPONSE, json.encode({
        id = task_id,
        trigger = "start",
        result = "",
        rc = 0,
    }))

    local world = read_file("/etc/apk/world")
    local ok = write_file("/etc/apk/world", rewrite_apk_world(world, new_entry))

    local end_msg = json.encode({
        id = task_id,
        trigger = "end",
        result = ok and ("apk world re-pinned to " .. new_entry) or "failed to write /etc/apk/world",
        rc = ok and 0 or 1,
    })
    publish_end_event(TOPIC_TX_TASK_RESPONSE, "apk_pin", task_id, end_msg, false)
    return true
end

local function handle_generic_task(payload_str)
    local data = json.decode(payload_str)
    if not data or not data.id then
        print("Invalid task payload format received.")
        return
    end

    if data.compat and not data.task then
        return handle_apk_pin(payload_str)
    end
    if not data.task then
        print("Invalid generic task payload format received.")
        return
    end

    local task_id = data.id
    local cmd = data.task
    local triggers = data.triggers or {"end"}

    if data.persist then
        register_task("generic", task_id, payload_str)
    end

    if table_contains(triggers, "start") then
        local start_msg = json.encode({
            id = task_id,
            trigger = "start",
            result = "",
            rc = 0
        })
        mqtt_publish_wrapper(TOPIC_TX_TASK_RESPONSE, start_msg)
    end

    local result_content, rc_val, original_size = run_command(cmd)

    if data.persist then
        unregister_task("generic", task_id)
    end

    if table_contains(triggers, "end") then
        local end_msg = json.encode({
            id = task_id,
            trigger = "end",
            result = result_content,
            rc = rc_val,
            truncated = original_size and true or nil,
            result_size = original_size,
        })
        publish_end_event(TOPIC_TX_TASK_RESPONSE, "generic", task_id, end_msg, data.persist)
    end
    return #(result_content or "") > GC_COLLECT_AFTER_BYTES
end

local function determine_changed_files(files_map)
    local changed_files = {}
    for target_path, content in pairs(files_map) do
        if read_file(target_path) ~= content then
            changed_files[target_path] = content
        end
    end
    return changed_files
end

local function get_changed_file_list(changed_files)
    local changed_file_list = {}
    for target_path, _ in pairs(changed_files) do
        table.insert(changed_file_list, target_path)
    end
    table.sort(changed_file_list)
    return changed_file_list
end

local function flatten_path(target_path)
    return (target_path:gsub("/", function() return BACKUP_FLATTEN_CHAR end))
end

local function get_backup_path(target_path)
    return BACKUP_DIR .. flatten_path(target_path)
end

local function backup_changed_files(changed_files)
    for target_path, _ in pairs(changed_files) do
        write_file(get_backup_path(target_path), read_file(target_path) or "")
    end
end

local function install_file(target_path, content)
    local dir = target_path:match("(.*/)[^/]+$")
    if dir and not file_exists(dir) then shell("mkdir -p " .. shq(dir)) end
    local staged_path = STAGING_DIR .. flatten_path(target_path)
    if write_file(staged_path, content) and os.rename(staged_path, target_path) then
        return true
    end
    os.remove(staged_path)
    return write_file(target_path, content)
end

local function deploy_changed_files(changed_files)
    for target_path, content in pairs(changed_files) do
        install_file(target_path, content)
    end
end

local function prefix_output_lines(out)
    if out == "" then
        return out
    end
    return " > " .. out:gsub("\n", "\n > ")
end

local function execute_command_sequence(cmds)
    local results = {}
    local success = true
    for _, cmd in ipairs(cmds) do
        table.insert(results, cmd)
        local out, rc, original_size = run_command(cmd)
        if original_size then
            out = out .. string.format("\n[output truncated: %d bytes total]", original_size)
        end
        table.insert(results, prefix_output_lines(out))
        if rc ~= 0 then
            success = false
            break
        end
    end
    return success, results
end

local function rollback_configuration(changed_files, apply_cmds)
    print("Configuration apply or verification failed. Executing rollback...")
    for target_path, _ in pairs(changed_files) do
        local backup = read_file(get_backup_path(target_path))
        if backup then install_file(target_path, backup) end
    end
    local apply_success, result_apply = execute_command_sequence(apply_cmds)
    return apply_success, result_apply
end

local function cleanup_config_backups()
    for _, name in ipairs(list_dir(BACKUP_DIR)) do os.remove(BACKUP_DIR .. name) end
end

local function verify_config(verify_cmds, apply_success)
    local verify_success = true
    local result_verify = {}
    if apply_success then
        verify_success, result_verify = execute_command_sequence(verify_cmds)
    end
    return verify_success, result_verify
end

local function config_update_verify_rollback(data, changed_files, apply_success, verify_success, result_verify)
    local apply_cmds = data.apply or {}
    local verify_cmds = data.verify or {}

    if verify_success == nil then
        verify_success, result_verify = verify_config(verify_cmds, apply_success)
    end
    result_verify = result_verify or {}

    local rollback_success = nil
    local result_rollback = {}
    if not apply_success or not verify_success then
        rollback_success, result_rollback = rollback_configuration(changed_files, apply_cmds)
    end

    if rollback_success ~= nil then
        eco.sleep(5)
    end

    return verify_success, result_verify, rollback_success, result_rollback
end

local function config_update_cleanup(task_id)
    cleanup_config_backups()
    unregister_task("config", task_id)
    release_config_lock()
end

local function handle_config_update(payload_str)
    local data = json.decode(payload_str)
    if not data or not data.id or not data.files then
        print("Invalid config payload format received.")
        return
    end

    local task_id = data.id
    local apply_cmds = data.apply or {}
    local verify_cmds = data.verify or {}
    local triggers = {"rcv", "start", "apply", "end"}

    if table_contains(triggers, "rcv") then
        local rcv_msg = json.encode({
            id = task_id,
            event = "rcv",
        })
        mqtt_publish_wrapper(TOPIC_TX_CONFIG_RESPONSE, rcv_msg)
    end

    local start_warning = ""
    local verify_success, result_verify = verify_config(verify_cmds, true)
    if not verify_success then
        print("Config update warning: Pre-update running-config does not pass verification.")
        start_warning = "Pre-update verification failed"
    end

    if table_contains(triggers, "start") then
        local start_msg = json.encode({
            id = task_id,
            event = "start",
            error = start_warning,
        })
        mqtt_publish_wrapper(TOPIC_TX_CONFIG_RESPONSE, start_msg)
    end

    if not acquire_config_lock() then
        print("Config update rejected: Another update is currently in progress.")
        local resp = json.encode({
            id = task_id,
            event = "end",
            error = "Update locked: Another configuration update is in progress"
        })
        publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, resp, true)
        return
    end

    register_task("config", task_id, payload_str)

    local changed_files = determine_changed_files(data.files)

    if next(changed_files) == nil then
        local resp = json.encode({
            id = task_id,
            event = "end"
        })
        publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, resp, true)
        release_config_lock()
        unregister_task("config", task_id)
        return
    end

    backup_changed_files(changed_files)
    deploy_changed_files(changed_files)

    local apply_msg = json.encode({ id = task_id, event = "apply", changed = list(get_changed_file_list(changed_files)) })
    mqtt_publish_wrapper(TOPIC_TX_CONFIG_RESPONSE, apply_msg)

    local apply_success, result_apply = execute_command_sequence(apply_cmds)
    eco.sleep(5)

    verify_success, result_verify = verify_config(verify_cmds, apply_success)
    local rollback_success, result_rollback
    verify_success, result_verify, rollback_success, result_rollback =
        config_update_verify_rollback(data, changed_files, apply_success, verify_success, result_verify)

    local end_msg = json.encode({
        id = task_id,
        event = "end",
        rollback_success = rollback_success,
        result_apply = list(result_apply),
        result_verify = list(result_verify),
        result_rollback = list(result_rollback),
        changed = list(get_changed_file_list(changed_files))
    })
    publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, end_msg, true)

    config_update_cleanup(task_id)
end

local function publish_upgrade_event(task_id, event, result, err)
    local msg = { id = task_id, event = event }
    if err then msg.error = err end
    if result and result ~= "" then msg.result = result end
    mqtt_publish_wrapper(TOPIC_TX_UPGRADE_RESPONSE, json.encode(msg))
end

local function stop_ram_heavy_services()
    shell(BOOTSTRAP_SCRIPT .. " free-ram")
end

local function restore_ram_heavy_services()
    shell(BOOTSTRAP_SCRIPT .. " restore-ram")
end

local function parse_df_available_kb(out)
    for line in out:gmatch("[^\n]+") do
        local available = line:match("^%S+%s+%S+%s+%S+%s+(%d+)")
        if available then return tonumber(available) end
    end
    return nil
end

local function read_tmp_free_kb()
    local _, out = shell("df -Pk /tmp")
    return parse_df_available_kb(out)
end

local function has_enough_free_ram_for_firmware_image(size_bytes)
    local needed_kb = math.ceil((size_bytes or 0) / 1024) + RAM_SAFETY_MARGIN_KB
    local mem_kb = read_mem_available_kb()
    local tmp_kb = read_tmp_free_kb()
    if not mem_kb or not tmp_kb then
        return false, string.format("could not determine free RAM (need %d kB)", needed_kb)
    end
    local free_kb = math.min(mem_kb, tmp_kb)
    if free_kb < needed_kb then
        return false, string.format("not enough free RAM: need %d kB, have %d kB", needed_kb, free_kb)
    end
    return true, ""
end

local function check_firmware_image_hash(want_hash)
    local _, sumout = shell("sha256sum " .. shq(UPGRADE_IMAGE_PATH))
    local got = sumout and sumout:match("^([0-9a-fA-F]+)")
    local matched = got and got:lower() == tostring(want_hash):lower()
    return matched, got
end

local function preflight_repo_script()
    return table.concat({
        'repo=$(cat /etc/apk/repositories.d/controller-agent.list 2>/dev/null | head -n1)',
        '[ -n "$repo" ] || { echo "no apk repo configured"; exit 1; }',
        'apk update >/dev/null 2>&1 || { echo "apk repo unreachable"; exit 1; }',
        'apk list controller-agent 2>/dev/null | grep -q . || { echo "controller-agent not available in repo"; exit 1; }',
        'echo ok',
    }, "\n")
end

local function handle_system_upgrade(payload_str)
    local data = json.decode(payload_str)
    if not data or not data.id or not data.url or not data.sha256 then
        print("Invalid system-upgrade payload format received.")
        return
    end

    local task_id = data.id
    publish_upgrade_event(task_id, "rcv")
    publish_upgrade_event(task_id, "start")

    if not acquire_config_lock() then
        print("Upgrade rejected: another update is currently in progress.")
        publish_upgrade_event(task_id, "apply", nil, "Update locked: another update is in progress")
        return
    end

    local services_stopped = false
    local function abort_upgrade(err)
        if services_stopped then restore_ram_heavy_services() end
        os.remove(UPGRADE_IMAGE_PATH)
        release_config_lock()
        publish_upgrade_event(task_id, "apply", nil, err)
    end

    local rc, out = shell(preflight_repo_script(), UPGRADE_PREFLIGHT_TIMEOUT_SEC)
    publish_upgrade_event(task_id, "preflight", trim(out))
    if rc ~= 0 then
        abort_upgrade(out ~= "" and ("preflight failed: " .. trim(out)) or "preflight failed")
        return
    end

    stop_ram_heavy_services()
    services_stopped = true

    shell("apk update >/dev/null 2>&1 && apk upgrade controller-agent-bootstrap >/dev/null 2>&1")

    local enough_ram, msg = has_enough_free_ram_for_firmware_image(data.size_bytes)
    if not enough_ram then
        abort_upgrade(msg)
        return
    end

    local _, rc = run_command("curl -fsSL --cacert /etc/controller-agent/certs/ca.crt -o " .. shq(UPGRADE_IMAGE_PATH) .. " " .. shq(data.url))
    publish_upgrade_event(task_id, "download")
    if rc ~= 0 then
        abort_upgrade("firmware download failed (rc=" .. rc .. ")")
        return
    end

    local image_hash_matched, image_hash = check_firmware_image_hash(data.sha256)
    publish_upgrade_event(task_id, "verify", image_hash and ("sha256=" .. image_hash:lower()) or "")
    if not image_hash_matched then
        abort_upgrade("firmware checksum mismatch")
        return
    end

    local compat_out, compat_rc = run_command("sysupgrade -T " .. shq(UPGRADE_IMAGE_PATH))
    publish_upgrade_event(task_id, "compat", trim(compat_out))
    if compat_rc ~= 0 then
        abort_upgrade("image incompatible or config cannot be preserved: " .. trim(compat_out))
        return
    end

    publish_end_event(TOPIC_TX_UPGRADE_RESPONSE, "upgrade", task_id, json.encode({ id = task_id, event = "apply" }), true)
    eco.sleep(2)

    shell("logger -t controller-agent " .. shq("firmware upgrade: flashing target version " .. (data.target_version or "unknown") .. " (device will reboot)"))

    local flag = (data.keep_config == false) and "-n " or ""
    run_command("sysupgrade " .. flag .. shq(UPGRADE_IMAGE_PATH))

    abort_upgrade("sysupgrade failed to start")
end

local function check_system_reboot()
    local sysinfo = ubus_conn:call("system", "info", {})
    if sysinfo and sysinfo.uptime and sysinfo.uptime < 60 then
        return true
    end
    return false
end

local function handle_leftover_generic_task(task_id, is_system_reboot)
    if is_system_reboot then
        local end_msg = json.encode({
            id = task_id,
            trigger = "end",
            result = "System rebooted during task execution",
            rc = 0
        })
        publish_end_event(TOPIC_TX_TASK_RESPONSE, "generic", task_id, end_msg, true)
    else
        print("Found leftover generic task file after network reconnect (no system reboot). Cleaning up.")
    end
    unregister_task("generic", task_id)
end

local function handle_leftover_config_task(task_id, filename, is_system_reboot)
    if config_lock_exists() then
        return
    end

    local f = io.open(TASK_DIR .. filename, "r")
    local payload_str = f and f:read("*all") or ""
    if f then f:close() end

    local data = json.decode(payload_str)
    if not data or not data.files then
        print("Leftover config task file is unreadable. Cleaning up.")
        unregister_task("config", task_id)
        return
    end
    local changed_files = determine_changed_files(data.files)
    local changed_file_list = get_changed_file_list(changed_files)

    if #changed_file_list ~= 0 then
        local end_msg = json.encode({
            id = task_id,
            event = "end",
            error = "Config-update failed. Update-task finished but config-files are not up-to-date",
            changed = list(changed_file_list)
        })
        publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, end_msg, true)
        config_update_cleanup(task_id)
        return
    end
    if not is_system_reboot then
        local end_msg = json.encode({
            id = task_id,
            event = "end",
            error = "Config-update failed. Apply commands might have failed",
            changed = list(changed_file_list)
        })
        publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, end_msg, true)
        config_update_cleanup(task_id)
        return
    end

    local verify_success, result_verify = verify_config(data.verify or {}, true)
    local rollback_success, result_rollback
    verify_success, result_verify, rollback_success, result_rollback =
        config_update_verify_rollback(data, changed_files, true, verify_success, result_verify)

    local result_apply = {}
    local end_msg = json.encode({
        id = task_id,
        event = "end",
        rollback_success = rollback_success,
        result_apply = list(result_apply),
        result_verify = list(result_verify),
        result_rollback = list(result_rollback),
        changed = list(changed_file_list)
    })
    publish_end_event(TOPIC_TX_CONFIG_RESPONSE, "config", task_id, end_msg, true)

    config_update_cleanup(task_id)
end

local function list_task_files()
    local names = list_dir(TASK_DIR)
    table.sort(names)
    return names
end

local function replay_pending_end_events()
    for _, filename in ipairs(list_task_files()) do
        if filename:sub(1, 4) == "end_" and not pending_end_files[filename] then
            local f = io.open(TASK_DIR .. filename, "r")
            local content = f and f:read("*all") or ""
            if f then f:close() end
            local topic, payload = content:match("^([^\n]*)\n(.*)$")
            if topic and topic ~= "" and payload and payload ~= "" then
                print("Re-sending unacknowledged end-event " .. filename)
                pending_end_files[filename] = true
                mqtt_publish_wrapper(topic, payload, {
                    on_acked = function()
                        os.remove(TASK_DIR .. filename)
                        pending_end_files[filename] = nil
                    end,
                })
            else
                os.remove(TASK_DIR .. filename)
            end
        end
    end
end

local function check_and_process_leftover_tasks()
    local is_system_reboot = check_system_reboot()
    for _, filename in ipairs(list_task_files()) do
        if filename:sub(1, 8) == "generic_" then
            local task_id = filename:sub(9)
            handle_leftover_generic_task(task_id, is_system_reboot)
        elseif filename:sub(1, 7) == "config_" then
            local task_id = filename:sub(8)
            handle_leftover_config_task(task_id, filename, is_system_reboot)
        end
    end
end

local active_count = { generic = 0, config = 0 }
local pending_generic_payloads = {}

local function count_active(kind)
    return active_count[kind] or 0
end

local run_generic_task

local function start_next_pending_generic()
    while #pending_generic_payloads > 0 and active_count.generic < LIMITS[profile].concurrency do
        run_generic_task(table.remove(pending_generic_payloads, 1))
    end
end

local function spawn_task(kind, fn)
    active_count[kind] = active_count[kind] + 1
    eco.run(function()
        local ok, err = pcall(fn)
        if not ok then
            print("Task coroutine failed: " .. tostring(err))
        end
        active_count[kind] = active_count[kind] - 1
        if kind == "generic" then start_next_pending_generic() end
    end)
end

function run_generic_task(payload_str)
    spawn_task("generic", function()
        local gc_every_task = LIMITS[profile].gc_every_task
        if handle_generic_task(payload_str) or gc_every_task then full_gc() end
    end)
end

local function dispatch_generic_task(payload_str)
    if count_active("generic") >= LIMITS[profile].concurrency then
        table.insert(pending_generic_payloads, payload_str)
    else
        run_generic_task(payload_str)
    end
end

local function dispatch_config_update(payload_str)
    spawn_task("config", function()
        handle_config_update(payload_str)
        full_gc()
    end)
end

local function dispatch_system_upgrade(payload_str)
    spawn_task("config", function()
        handle_system_upgrade(payload_str)
        full_gc()
    end)
end

local end_events_replayed = false
local leftover_recovery_running = false

local function handle_mqtt_on_connect()
    print("Connected to broker as: " .. client_id)
    if leftover_recovery_running then return end
    leftover_recovery_running = true
    eco.run(function()
        local ok, err = pcall(function()
            if not end_events_replayed then
                end_events_replayed = true
                replay_pending_end_events()
            end
            check_and_process_leftover_tasks()
        end)
        if not ok then print("Leftover-task recovery failed: " .. tostring(err)) end
        leftover_recovery_running = false
    end)
end

local function handle_mqtt_on_message(topic, payload_str)
    if debug_logging then
        print("Received message on topic [" .. topic .. "]: " .. tostring(payload_str))
    else
        local id = tostring(payload_str):match('^%s*{%s*"id"%s*:%s*"([^"]*)"') or "?"
        print(string.format("Received task on %s: id=%s (%d bytes)", topic, id, #tostring(payload_str)))
    end
    if topic:match("/rx/config$") then
        dispatch_config_update(payload_str)
    elseif topic:match("/rx/task$") then
        dispatch_generic_task(payload_str)
    elseif topic:match("/rx/upgrade$") then
        dispatch_system_upgrade(payload_str)
    end
end

local function decide_memory_profile(avail_kb, current, enter_kb, exit_kb)
    if avail_kb < enter_kb then
        return "low"
    elseif avail_kb > exit_kb then
        return "normal"
    end
    return current
end

local function update_memory_state(avail_kb)
    if not avail_kb then return end
    local new_profile = decide_memory_profile(avail_kb, profile, lowmem_enter_kb, lowmem_exit_kb)
    if new_profile == profile then return end
    profile = new_profile
    print(string.format("memory profile: %s (MemAvailable=%d kB)", profile, avail_kb))
    if mqtt then mqtt:set_limits(LIMITS[profile].outbox_msgs, LIMITS[profile].outbox_bytes) end
    if profile == "normal" then start_next_pending_generic() end
end

local function heartbeat_payload()
    local sysinfo = ubus_conn and ubus_conn:call("system", "info", {})
    if not sysinfo then return nil end
    return json.encode({
        type = "heartbeat",
        uptime = sysinfo.uptime,
        mem = sysinfo.mem,
        v = package_version,
        bv = bootstrap_version,
        fw = firmware_version,
        mem_rss_anon_kb = read_rss_anon_kb(),
        mem_lua_kb = math.floor(collectgarbage("count") + 0.5),
        profile = profile
    })
end

-- BEGIN TEST-ONLY
if select("#", ...) ~= 0 then
    return {
        table_contains = table_contains,
        shell = shell,
        read_file = read_file,
        write_file = write_file,
        install_file = install_file,
        register_task = register_task,
        unregister_task = unregister_task,
        config_lock_exists = config_lock_exists,
        acquire_config_lock = acquire_config_lock,
        release_config_lock = release_config_lock,
        run_command = run_command,
        truncate_output = truncate_output,
        trim = trim,
        rewrite_apk_world = rewrite_apk_world,
        handle_apk_pin = handle_apk_pin,
        handle_generic_task = handle_generic_task,
        determine_changed_files = determine_changed_files,
        get_changed_file_list = get_changed_file_list,
        get_backup_path = get_backup_path,
        backup_changed_files = backup_changed_files,
        deploy_changed_files = deploy_changed_files,
        execute_command_sequence = execute_command_sequence,
        prefix_output_lines = prefix_output_lines,
        rollback_configuration = rollback_configuration,
        cleanup_config_backups = cleanup_config_backups,
        handle_config_update = handle_config_update,
        verify_config = verify_config,
        config_update_cleanup = config_update_cleanup,
        config_update_verify_rollback = config_update_verify_rollback,
        handle_system_upgrade = handle_system_upgrade,
        publish_upgrade_event = publish_upgrade_event,
        preflight_repo_script = preflight_repo_script,
        stop_ram_heavy_services = stop_ram_heavy_services,
        restore_ram_heavy_services = restore_ram_heavy_services,
        parse_df_available_kb = parse_df_available_kb,
        read_tmp_free_kb = read_tmp_free_kb,
        has_enough_free_ram_for_firmware_image = has_enough_free_ram_for_firmware_image,
        check_firmware_image_hash = check_firmware_image_hash,
        check_system_reboot = check_system_reboot,
        handle_leftover_generic_task = handle_leftover_generic_task,
        handle_leftover_config_task = handle_leftover_config_task,
        check_and_process_leftover_tasks = check_and_process_leftover_tasks,
        replay_pending_end_events = replay_pending_end_events,
        publish_end_event = publish_end_event,
        handle_mqtt_on_connect = handle_mqtt_on_connect,
        handle_mqtt_on_message = handle_mqtt_on_message,
        heartbeat_payload = heartbeat_payload,
        read_rss_anon_kb = read_rss_anon_kb,
        read_package_version = read_package_version,
        configure_gc = configure_gc,
        _set_full_gc_for_testing = function(fn) full_gc = fn end,
        _set_debug_for_testing = function(on) debug_logging = on end,
        _set_version_for_testing = function(v) package_version = v end,
        _set_bootstrap_version_for_testing = function(v) bootstrap_version = v end,
        MAX_CONCURRENT_GENERIC_TASKS = MAX_CONCURRENT_GENERIC_TASKS,
        LIMITS = LIMITS,
        read_mem_available_kb = read_mem_available_kb,
        update_memory_state = update_memory_state,
        decide_memory_profile = decide_memory_profile,
        get_profile = function() return profile end,
        output_limit = output_limit,
        MAX_TASK_OUTPUT_BYTES = MAX_TASK_OUTPUT_BYTES,
        dispatch_generic_task = dispatch_generic_task,
        dispatch_config_update = dispatch_config_update,
        dispatch_system_upgrade = dispatch_system_upgrade,
        get_active_task_count = count_active,
        get_pending_generic_count = function() return #pending_generic_payloads end,
        _set_mqtt_client_for_testing = function(client) mqtt = client end,
        _set_ubus_conn_for_testing = function(conn) ubus_conn = conn end,
        _set_client_id_for_testing = function(id) client_id = id end,
        _set_max_output_for_testing = function(n) configured_max_output = n end,
        _set_command_timeout_for_testing = function(sec) command_timeout_sec = sec end,
        _set_firmware_version_for_testing = function(v) firmware_version = v end,
        _set_shell_for_testing = function(fn) shell = fn end,
        _set_run_command_for_testing = function(fn) run_command = fn end,
    }
end
-- END TEST-ONLY

local function startup()
    configure_gc()
    shell("mkdir -p " .. shq(TASK_DIR) .. " " .. shq(BACKUP_DIR) .. " " .. shq(STAGING_DIR))
    shell("chmod 700 " .. shq(TASK_DIR) .. " " .. shq(BACKUP_DIR) .. " " .. shq(STAGING_DIR))

    local x = uci.cursor()
    local server_host = x:get("controller-agent", "main", "server") or "openwrt.internal"
    local server_port = tonumber((x:get("controller-agent", "main", "server_port"))) or 8883
    local connect_id = x:get("controller-agent", "main", "connect_id")
    local connect_key = x:get("controller-agent", "main", "connect_key")
    debug_logging = x:get("controller-agent", "main", "debug") == "1"
    package_version = read_package_version(VERSION_FILE)
    bootstrap_version = read_package_version(BOOTSTRAP_VERSION_FILE)
    local configured_output_limit = tonumber((x:get("controller-agent", "main", "max_output_bytes")))
    if configured_output_limit and configured_output_limit > 0 then
        configured_max_output = math.tointeger(configured_output_limit)
    end
    lowmem_enter_kb = tonumber((x:get("controller-agent", "main", "lowmem_enter_kb"))) or LOWMEM_ENTER_KB
    lowmem_exit_kb = tonumber((x:get("controller-agent", "main", "lowmem_exit_kb"))) or LOWMEM_EXIT_KB

    if not connect_id or not connect_key then
        print("Missing connect_id or connect_key in UCI configuration. Exiting.")
        os.exit(1)
    end

    client_id = connect_id

    ubus_conn = ubus.connect()
    if not ubus_conn then
        print("Failed to connect to UBUS.")
        os.exit(1)
    end

    local board = ubus_conn:call("system", "board", {})
    firmware_version = board and board.release and board.release.version

    mqtt = Mqtt.new({
        host = server_host,
        port = server_port,
        ca = "/etc/controller-agent/certs/ca.crt",
        cert = "/etc/controller-agent/certs/client.crt",
        key = "/etc/controller-agent/certs/client.key",
        client_id = client_id,
        username = connect_id,
        password = connect_key,
        heartbeat = {
            topic = MQTT_PREFIX .. client_id .. TOPIC_TX_HEARTBEAT,
            interval = HEARTBEAT_INTERVAL_SEC,
            payload = heartbeat_payload,
        },
        on_connect = handle_mqtt_on_connect,
        on_message = handle_mqtt_on_message,
        log = function(msg) print("[mqtt] " .. msg) end,
    })
    mqtt:subscribe(MQTT_PREFIX .. client_id .. TOPIC_RX_TASK, 1)
    mqtt:subscribe(MQTT_PREFIX .. client_id .. TOPIC_RX_CONFIG, 1)
    mqtt:subscribe(MQTT_PREFIX .. client_id .. TOPIC_RX_UPGRADE, 1)
    mqtt:start()

    eco.run(function()
        while true do
            update_memory_state(read_mem_available_kb())
            eco.sleep(MEMORY_CHECK_INTERVAL_SEC)
        end
    end)
end

eco.run(function()
    local ok, err = pcall(startup)
    if not ok then
        print("Agent startup failed: " .. tostring(err))
        os.exit(1)
    end
end)
