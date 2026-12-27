#!/usr/bin/eco

-- Unit tests for controller-agent.lua (CHANGELOG.md v0.0.43). Runs under `eco` in the throwaway
-- OpenWrt userland scripts/dev/test_unit_client_service.sh builds: real lua-eco 3.x/4.x (shell
-- commands, files), only MQTT and ubus faked.
--
-- Anything that waits must run in an eco coroutine: the whole body runs in one eco.run().

local module_dir = os.getenv("AGENT_MODULE_DIR") or "/mod"
package.path = module_dir .. "/?.lua;" .. package.path

local eco = rawget(_G, "eco") or require("eco")

-- Directories the agent assumes exist (normally created by controller-agent.lua's startup block).
os.execute("mkdir -p /etc/controller-agent/tasks /etc/controller-agent/config_backup /etc/controller-agent/staging /etc/controller-agent/certs")
os.execute("chmod 700 /etc/controller-agent/tasks /etc/controller-agent/config_backup /etc/controller-agent/staging")

local agent = require("controller-agent")
local json = require("controller-agent-json")

local tests_passed = 0
local tests_failed = 0

local COLOR_GREEN = "\27[32m"
local COLOR_RED = "\27[31m"
local COLOR_RESET = "\27[0m"

local function assert_eq(test_name, expected, actual)
    if expected == actual then
        print(COLOR_GREEN .. "✅ [PASS] " .. test_name .. COLOR_RESET)
        tests_passed = tests_passed + 1
    else
        print(string.format(COLOR_RED .. "❌ [FAIL] %s (Expected: %s, Got: %s)" .. COLOR_RESET, test_name, tostring(expected), tostring(actual)))
        tests_failed = tests_failed + 1
    end
end

local function assert_true(test_name, condition)
    assert_eq(test_name, true, condition == true)
end

-- Polls (yielding) until cond() is true or the timeout elapses.
local function wait_until(cond, timeout_sec)
    local deadline = os.time() + (timeout_sec or 10)
    while not cond() do
        if os.time() > deadline then return false end
        eco.sleep(0.1)
    end
    return true
end

local function read_file(path)
    local f = io.open(path, "r")
    if not f then return nil end
    local c = f:read("*all")
    f:close()
    return c
end

local function file_exists(path) return read_file(path) ~= nil end

local function write_file(path, content)
    local f = assert(io.open(path, "w"))
    f:write(content)
    f:close()
end

-- Mock MQTT: records every publish() (no real connection) and keeps on_acked callbacks so tests
-- decide when the broker acks (ack_all).
local function new_mock_mqtt()
    local mock = { published = {}, pending_acks = {} }
    function mock:publish(topic, payload, qos, popts)
        table.insert(self.published, { topic = topic, payload = payload, qos = qos, opts = popts })
        if popts and popts.on_acked then table.insert(self.pending_acks, popts.on_acked) end
        return true, "sent"
    end
    function mock:set_limits(max_msgs, max_bytes)
        self.limits = { max_msgs, max_bytes }
    end
    function mock:ack_all()
        local acks = self.pending_acks
        self.pending_acks = {}
        for _, fn in ipairs(acks) do fn() end
    end
    function mock:subscribe() return true end
    return mock
end

local function find_config_response(mock_mqtt, event)
    for _, m in ipairs(mock_mqtt.published) do
        if m.topic:match("/tx/config_response$") then
            local data = json.decode(m.payload)
            if data and data.event == event then return data end
        end
    end
    return nil
end

local function find_task_response(mock_mqtt, trigger)
    for _, m in ipairs(mock_mqtt.published) do
        if m.topic:match("/tx/task_response$") then
            local data = json.decode(m.payload)
            if data and data.trigger == trigger then return data end
        end
    end
    return nil
end

local function find_upgrade_response(mock_mqtt, event)
    for _, m in ipairs(mock_mqtt.published) do
        if m.topic:match("/tx/upgrade_response$") then
            local data = json.decode(m.payload)
            if data and data.event == event then return data end
        end
    end
    return nil
end

local function make_ubus_mock(uptime)
    return {
        call = function(_self, _obj, _method, _params)
            return { uptime = uptime, mem = {} }
        end,
    }
end

local mock_mqtt = new_mock_mqtt()
agent._set_mqtt_client_for_testing(mock_mqtt)
agent._set_client_id_for_testing("test-connect-id")

eco.run(function()
print("=== Running Controller Agent Unit Tests ===")

-- -------------------------------------------------------------
-- 1. Utility Tests
-- -------------------------------------------------------------
assert_eq("table_contains found", true, agent.table_contains({"start", "apply", "end"}, "apply"))
assert_eq("table_contains missing", false, agent.table_contains({"start", "apply", "end"}, "invalid"))
assert_eq("table_contains nil table", false, agent.table_contains(nil, "apply"))

local backup_path = agent.get_backup_path("/etc/config/network")
assert_eq("backup path flattening", "/etc/controller-agent/config_backup/%etc%config%network", backup_path)

assert_eq("rewrite_apk_world replaces an existing pin",
    "other\ncontroller-agent~1.2\n", agent.rewrite_apk_world("other\ncontroller-agent~1.1\n", "controller-agent~1.2"))
assert_eq("rewrite_apk_world replaces a bare controller-agent entry",
    "controller-agent~1.2\n", agent.rewrite_apk_world("controller-agent\n", "controller-agent~1.2"))
assert_eq("rewrite_apk_world appends when absent",
    "base\ncontroller-agent~1.2\n", agent.rewrite_apk_world("base\n", "controller-agent~1.2"))
assert_eq("rewrite_apk_world appends to a nil world",
    "controller-agent~1.2\n", agent.rewrite_apk_world(nil, "controller-agent~1.2"))
assert_eq("rewrite_apk_world drops empty lines and keeps the rest",
    "a\nb\ncontroller-agent~1.2\n", agent.rewrite_apk_world("a\n\nb\n", "controller-agent~1.2"))

assert_eq("parse_df_available_kb reads the available column",
    61317, agent.parse_df_available_kb("Filesystem 1024-blocks Used Available Capacity Mounted on\ntmpfs 61440 123 61317 0% /tmp"))
assert_eq("parse_df_available_kb returns nil on garbage", nil, agent.parse_df_available_kb("not df output"))

assert_eq("decide_memory_profile below enter -> low", "low", agent.decide_memory_profile(1000, "normal", 16384, 24576))
assert_eq("decide_memory_profile above exit -> normal", "normal", agent.decide_memory_profile(99999, "low", 16384, 24576))
assert_eq("decide_memory_profile in the band keeps low", "low", agent.decide_memory_profile(20000, "low", 16384, 24576))
assert_eq("decide_memory_profile in the band keeps normal", "normal", agent.decide_memory_profile(20000, "normal", 16384, 24576))

-- -------------------------------------------------------------
-- 2. Change Detection Tests (in-memory comparison, no md5sum)
-- -------------------------------------------------------------
local tmp_target = os.tmpname()
local f = io.open(tmp_target, "w")
f:write("original config content")
f:close()

local changed_files = agent.determine_changed_files({ [tmp_target] = "new modified config content" })
assert_eq("determine_changed_files maps the target to its new content", "new modified config content", changed_files[tmp_target])

local changed_list = agent.get_changed_file_list(changed_files)
assert_eq("get_changed_file_list count", 1, #changed_list)
assert_eq("get_changed_file_list target match", tmp_target, changed_list[1])
assert_eq("get_changed_file_list is sorted", "/a,/b",
    table.concat(agent.get_changed_file_list({ ["/b"] = "x", ["/a"] = "y" }), ","))

local unchanged = agent.determine_changed_files({ [tmp_target] = "original config content" })
assert_eq("determine_changed_files reports no change for identical content", nil, next(unchanged))

local missing_target = os.tmpname()
os.remove(missing_target)
assert_true("a target that does not exist yet counts as changed",
    agent.determine_changed_files({ [missing_target] = "" })[missing_target] ~= nil)

os.remove(tmp_target)

-- -------------------------------------------------------------
-- 3. Concurrency Lock Tests
-- -------------------------------------------------------------
agent.release_config_lock()

assert_eq("lock does not exist initially", false, agent.config_lock_exists())
assert_eq("acquire config lock succeeds", true, agent.acquire_config_lock())
assert_eq("lock exists after acquisition", true, agent.config_lock_exists())
assert_eq("subsequent lock acquisition fails", false, agent.acquire_config_lock())

agent.release_config_lock()
assert_eq("lock removed after release", false, agent.config_lock_exists())

agent.shell("mkdir /tmp/agent_config_lock && touch -d @" .. (os.time() - 61 * 60) .. " /tmp/agent_config_lock")
assert_eq("a lock older than CONFIG_LOCK_TIMEOUT_MIN is taken over", true, agent.acquire_config_lock())
assert_eq("... and is fresh afterwards", false, agent.acquire_config_lock())
agent.release_config_lock()

-- -------------------------------------------------------------
-- 4. Task Registration & Unregistration Tests
-- -------------------------------------------------------------
local test_task_id = "test-999"
agent.register_task("generic", test_task_id, '{"id":"test-999","task":"echo hello"}')
local reg_file = io.open("/etc/controller-agent/tasks/generic_test-999", "r")
assert_true("register_task writes task file", reg_file ~= nil)
if reg_file then reg_file:close() end

agent.unregister_task("generic", test_task_id)
local unreg_file = io.open("/etc/controller-agent/tasks/generic_test-999", "r")
assert_eq("unregister_task removes task file", nil, unreg_file)

-- -------------------------------------------------------------
-- 5. Backup / Deploy Tests (changed_files maps target_path -> new content)
-- -------------------------------------------------------------
local bkp_target = os.tmpname()
local bf = io.open(bkp_target, "w"); bf:write("backup-me"); bf:close()
agent.backup_changed_files({ [bkp_target] = "new" })
local bkp_backup_path = agent.get_backup_path(bkp_target)
assert_eq("backup_changed_files saves the current content", "backup-me", read_file(bkp_backup_path))
os.remove(bkp_backup_path)
os.remove(bkp_target)

local new_target = os.tmpname()
os.remove(new_target)
agent.backup_changed_files({ [new_target] = "new" })
local new_backup_path = agent.get_backup_path(new_target)
assert_eq("backup_changed_files saves an empty backup for a file that did not exist", "", read_file(new_backup_path))
os.remove(new_backup_path)

-- /etc/config shares a filesystem with the staging dir: staged + renamed
local deploy_target = "/etc/config/agent-test-deploy"
agent.deploy_changed_files({ [deploy_target] = "deployed-content" })
assert_eq("deploy_changed_files writes the target file", "deployed-content", read_file(deploy_target))
assert_eq("the staged file is gone after the rename", nil,
    read_file("/etc/controller-agent/staging/%etc%config%agent-test-deploy"))
assert_eq("a deployed file gets mode 644 (umask)", "-rw-r--r--", (select(2, agent.shell("ls -l " .. deploy_target)) or ""):match("^%S+"))
os.remove(deploy_target)

-- /tmp may be tmpfs (another filesystem): rename fails, file written in place
local other_fs_target = os.tmpname()
agent.deploy_changed_files({ [other_fs_target] = "other-fs" })
assert_eq("deploy_changed_files writes a target outside /etc (rename or in-place fallback)", "other-fs", read_file(other_fs_target))
assert_eq("... and leaves no staged file behind", nil,
    read_file("/etc/controller-agent/staging/" .. other_fs_target:gsub("/", "%%")))
os.remove(other_fs_target)

local nested_target = "/tmp/agent-test-new-dir/sub/file.conf"
agent.deploy_changed_files({ [nested_target] = "nested" })
assert_eq("deploy_changed_files creates missing target directories", "nested", read_file(nested_target))
agent.shell("rm -rf /tmp/agent-test-new-dir")

-- -------------------------------------------------------------
-- 6. run_command (one sh process, timeout in the agent), Command Sequence & Rollback Tests
-- -------------------------------------------------------------
local rc_out, rc_rc = agent.run_command("echo out; echo err >&2; exit 42")
assert_eq("run_command propagates the exit code", 42, rc_rc)
assert_eq("run_command captures stdout and stderr", "out\nerr", rc_out)

local q_out = agent.run_command("printf '%s' \"it's \\\"quoted\\\"\"")
assert_eq("run_command passes quotes through unchanged", "it's \"quoted\"", q_out)

local ml_out, ml_rc = agent.run_command("a=1\nb=2\necho $((a + b))")
assert_eq("run_command runs multi-line commands", "3", ml_out)
assert_eq("... with rc 0", 0, ml_rc)

local syn_out, syn_rc = agent.run_command("if then")
assert_eq("a syntax error is a failure (rc 2)", 2, syn_rc)
assert_true("... and its message is in the output", syn_out:match("syntax error") ~= nil)

agent._set_command_timeout_for_testing(2)
local to_started = os.time()
local to_out, to_rc = agent.run_command("echo before; sleep 30")
agent._set_command_timeout_for_testing(1800)
assert_eq("a command exceeding the timeout is killed with rc 124", 124, to_rc)
assert_true("... promptly (not after the command's own 30 s)", os.time() - to_started < 10)
assert_true("... keeping its output so far", to_out:match("^before") ~= nil)
assert_true("... plus the timeout marker", to_out:match("%[AGENT TIMEOUT: Command exceeded 2 seconds limit%]$") ~= nil)
assert_eq("run_command leaves no output file behind", "", select(2, agent.shell("ls /tmp/agent-*.out 2>/dev/null")))

local seq_success, seq_results = agent.execute_command_sequence({ "echo step1", "echo step2" })
assert_eq("execute_command_sequence succeeds for passing commands", true, seq_success)
assert_eq("execute_command_sequence records every command and its output", 4, #seq_results)
assert_eq("the command itself is recorded un-prefixed", "echo step1", seq_results[1])
assert_eq("the command's output is prefixed so it reads as output", " > step1", seq_results[2])
assert_true("execute_command_sequence captures command output", seq_results[2] and seq_results[2]:match("step1") ~= nil)
assert_eq("every line of a multi-line output is prefixed", " > a\n > b", agent.prefix_output_lines("a\nb"))

local fail_success, fail_results = agent.execute_command_sequence({ "echo ok", "false", "echo never" })
assert_eq("execute_command_sequence stops at the first failing command", false, fail_success)
assert_eq("execute_command_sequence does not run commands after a failure", 4, #fail_results)

local rb_target = "/tmp/rollback_target.conf"
local rtf = io.open(rb_target, "w"); rtf:write("current-broken"); rtf:close()
local rb_backup_path = agent.get_backup_path(rb_target)
local rbf = io.open(rb_backup_path, "w"); rbf:write("known-good"); rbf:close()

local rb_success = agent.rollback_configuration({ [rb_target] = "current-broken" }, { "true" })
assert_eq("rollback_configuration reports success", true, rb_success)
local rb_check = io.open(rb_target, "r")
assert_eq("rollback_configuration restores the backed-up content", "known-good", rb_check:read("*all"))
rb_check:close()
os.remove(rb_target)
os.remove(rb_backup_path)

local created_target = os.tmpname()
os.remove(created_target)
agent.backup_changed_files({ [created_target] = "created-by-the-failed-update" })
local cf = io.open(created_target, "w"); cf:write("created-by-the-failed-update"); cf:close()
local created_ok = agent.rollback_configuration({ [created_target] = "created-by-the-failed-update" }, { "true" })
assert_eq("rollback_configuration succeeds for a file the update created", true, created_ok)
local created_check = io.open(created_target, "r")
assert_eq("rollback_configuration erases a file the update created", "", created_check:read("*all"))
created_check:close()
os.remove(created_target)
os.remove(agent.get_backup_path(created_target))

-- -------------------------------------------------------------
-- 7. handle_generic_task Tests
-- -------------------------------------------------------------
mock_mqtt.published = {}
agent.handle_generic_task(json.encode({ id = "gt-1", task = "echo hello-task", triggers = { "start", "end" } }))

local gt_start = find_task_response(mock_mqtt, "start")
local gt_end = find_task_response(mock_mqtt, "end")
assert_true("handle_generic_task publishes a start trigger", gt_start ~= nil)
assert_true("handle_generic_task publishes an end trigger", gt_end ~= nil)
assert_eq("handle_generic_task end trigger has rc 0", 0, gt_end and gt_end.rc)
assert_true("handle_generic_task end trigger contains command output", gt_end and gt_end.result and gt_end.result:match("hello%-task") ~= nil)
assert_eq("handle_generic_task cleans up its task file", nil, io.open("/etc/controller-agent/tasks/generic_gt-1", "r"))

-- Without persist, the task file must never be written at all - checked from inside the task's
-- own command, since handle_generic_task has already unregistered the file by the time it returns.
mock_mqtt.published = {}
agent.handle_generic_task(json.encode({
    id = "gt-2",
    task = "test -f /etc/controller-agent/tasks/generic_gt-2 && echo PERSISTED || echo SKIPPED",
    triggers = { "end" }
}))
local gt2_end = find_task_response(mock_mqtt, "end")
assert_true("handle_generic_task without persist never writes a task file", gt2_end and gt2_end.result and gt2_end.result:match("SKIPPED") ~= nil)

-- persist = true restores the old always-write behavior.
mock_mqtt.published = {}
agent.handle_generic_task(json.encode({
    id = "gt-3",
    task = "test -f /etc/controller-agent/tasks/generic_gt-3 && echo PERSISTED || echo SKIPPED",
    triggers = { "end" },
    persist = true
}))
local gt3_end = find_task_response(mock_mqtt, "end")
assert_true("handle_generic_task with persist=true writes a task file", gt3_end and gt3_end.result and gt3_end.result:match("PERSISTED") ~= nil)
assert_eq("handle_generic_task cleans up its task file even when persisted", nil, io.open("/etc/controller-agent/tasks/generic_gt-3", "r"))

-- -------------------------------------------------------------
-- 8. handle_config_update Tests
--    (#changed_files==0 used to always be true for a non-array dict, so the
--    happy path below used to silently do nothing)
-- -------------------------------------------------------------

-- 8a. Happy path: content changes, apply + verify succeed, no rollback
mock_mqtt.published = {}
local happy_target = "/tmp/cfg_target_happy.conf"
local htf = io.open(happy_target, "w"); htf:write("original-content"); htf:close()

agent.handle_config_update(json.encode({
    id = "cfg-happy",
    files = { [happy_target] = "updated-content" },
    apply = { "true" },
    verify = { "true" },
}))

local happy_content_f = io.open(happy_target, "r")
assert_eq("config update happy path deploys the new content", "updated-content", happy_content_f:read("*all"))
happy_content_f:close()

local happy_end = find_config_response(mock_mqtt, "end")
assert_true("config update happy path publishes an end event", happy_end ~= nil)
assert_eq("config update happy path reports no rollback attempted", nil, happy_end and happy_end.rollback_success)
local happy_apply = find_config_response(mock_mqtt, "apply")
assert_eq("the apply event lists the changed target paths", happy_target,
    happy_apply and type(happy_apply.changed) == "table" and happy_apply.changed[1])
assert_eq("... as an array, like the end event", 1, happy_apply and happy_apply.changed and #happy_apply.changed)
assert_eq("config update happy path releases the lock", false, agent.config_lock_exists())
os.remove(happy_target)

-- 8b. No-change path: identical content should be a no-op, not a deploy
mock_mqtt.published = {}
local nochange_target = "/tmp/cfg_target_nochange.conf"
local nctf = io.open(nochange_target, "w"); nctf:write("same-content"); nctf:close()

agent.handle_config_update(json.encode({
    id = "cfg-nochange",
    files = { [nochange_target] = "same-content" },
    apply = { "true" },
    verify = { "true" },
}))

local nochange_end = find_config_response(mock_mqtt, "end")
assert_true("no-change config update publishes an end event", nochange_end ~= nil)
assert_eq("no-change config update reports no rollback attempted", nil, nochange_end and nochange_end.rollback_success)
local changed_count = 0
if nochange_end and nochange_end.changed then
    for _ in pairs(nochange_end.changed) do changed_count = changed_count + 1 end
end
assert_eq("no-change config update reports zero changed files", 0, changed_count)
os.remove(nochange_target)

-- 8c. Rollback path: verify fails -> original content must be restored
mock_mqtt.published = {}
local rollback_target = "/tmp/cfg_target_rollback.conf"
local rttf = io.open(rollback_target, "w"); rttf:write("original-content"); rttf:close()

agent.handle_config_update(json.encode({
    id = "cfg-rollback",
    files = { [rollback_target] = "broken-content" },
    apply = { "true" },
    verify = { "false" },
}))

local rollback_content_f = io.open(rollback_target, "r")
assert_eq("failed verification rolls back to the original content", "original-content", rollback_content_f:read("*all"))
rollback_content_f:close()

local rollback_end = find_config_response(mock_mqtt, "end")
assert_true("rollback path publishes an end event", rollback_end ~= nil)
assert_eq("rollback path reports rollback_success = true", true, rollback_end and rollback_end.rollback_success)
assert_eq("rollback path releases the lock", false, agent.config_lock_exists())
os.remove(rollback_target)

-- 8c2. Rollback-itself-fails: apply fails and the reapply rerun fails too - files are still
-- restored (backup-copy is unconditional), but rollback_success must be false (reapply returned non-zero).
mock_mqtt.published = {}
local failedrb_target = "/tmp/cfg_target_failed_rollback.conf"
local frbtf = io.open(failedrb_target, "w"); frbtf:write("original-content"); frbtf:close()

agent.handle_config_update(json.encode({
    id = "cfg-failed-rollback",
    files = { [failedrb_target] = "broken-content" },
    apply = { "false" },
    verify = { "true" },
}))

local failedrb_content_f = io.open(failedrb_target, "r")
assert_eq("rollback-itself-fails path still restores the original content", "original-content", failedrb_content_f:read("*all"))
failedrb_content_f:close()

local failedrb_end = find_config_response(mock_mqtt, "end")
assert_true("rollback-itself-fails path publishes an end event", failedrb_end ~= nil)
assert_eq("rollback-itself-fails path reports rollback_success = false", false, failedrb_end and failedrb_end.rollback_success)
assert_eq("rollback-itself-fails path releases the lock", false, agent.config_lock_exists())
os.remove(failedrb_target)

-- 8d. Lock contention: a config update already in progress must be rejected
mock_mqtt.published = {}
assert_true("pre-acquire the lock for the contention test", agent.acquire_config_lock())

agent.handle_config_update(json.encode({
    id = "cfg-locked",
    files = { ["/tmp/cfg_target_locked.conf"] = "content" },
    apply = { "true" },
    verify = { "true" },
}))

local locked_end = find_config_response(mock_mqtt, "end")
assert_true("locked config update is rejected with an end event", locked_end ~= nil)
assert_true("locked config update reports a lock error", locked_end and locked_end.error and locked_end.error:match("locked") ~= nil)
assert_eq("locked config update reports no rollback attempted", nil, locked_end and locked_end.rollback_success)

agent.release_config_lock()

-- -------------------------------------------------------------
-- 8e. handle_system_upgrade Tests
-- -------------------------------------------------------------
-- The upgrade handler refuses to flash unless the firstboot reinstall is possible (apk repo
-- reachable + controller-agent available). With no repo, preflight fails and the upgrade aborts
-- before touching services/downloading - the deterministic path tested here.
mock_mqtt.published = {}
agent.handle_system_upgrade(json.encode({
    id = "up-no-repo",
    url = "https://controller.invalid/fwdl",
    sha256 = "abc123",
    size_bytes = 1024,
    target_version = "25.12.6",
}))

local up_rcv = find_upgrade_response(mock_mqtt, "rcv")
assert_true("system upgrade publishes rcv", up_rcv ~= nil and up_rcv.id == "up-no-repo")
local up_start = find_upgrade_response(mock_mqtt, "start")
assert_true("system upgrade publishes start", up_start ~= nil)
local up_preflight = find_upgrade_response(mock_mqtt, "preflight")
assert_true("system upgrade publishes a preflight event", up_preflight ~= nil)
local up_apply = find_upgrade_response(mock_mqtt, "apply")
assert_true("system upgrade aborts with an apply event", up_apply ~= nil)
assert_true("aborted upgrade reports an error", up_apply and up_apply.error and up_apply.error ~= "")
assert_true("aborted upgrade names the failure", up_apply and up_apply.error and (up_apply.error:match("preflight") or up_apply.error:match("repo")) ~= nil)
assert_eq("aborted upgrade releases the config lock", false, agent.config_lock_exists())

-- An invalid payload is rejected outright.
mock_mqtt.published = {}
agent.handle_system_upgrade(json.encode({ id = "up-bad" }))
assert_eq("invalid upgrade payload publishes nothing", 0, #mock_mqtt.published)

-- An incompatible image (sysupgrade -T fails) aborts after download and must remove the image
-- from /tmp. shell/run_command are faked so only the compatibility check fails (real abort path).
local orig_shell = agent.shell
local orig_run_command = agent.run_command
local FAKE_SHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
local function fake_shell(cmd, timeout)
    if cmd:find("df -Pk /tmp", 1, true) then
        return 0, "Filesystem 1024-blocks Used Available Capacity Mounted on\ntmpfs 1000000 1000 999000 1% /tmp"
    end
    if cmd:find("sha256sum", 1, true) then
        return 0, FAKE_SHA256 .. "  /tmp/firmware-upgrade.bin"
    end
    return 0, "ok"
end
local function fake_run_command(cmd_str)
    if cmd_str:find("curl", 1, true) then
        write_file("/tmp/firmware-upgrade.bin", "fake firmware image")
        return "downloaded", 0
    end
    if cmd_str:find("sysupgrade -T", 1, true) then
        return "Device not supported by this image", 1
    end
    return "", 0
end
agent._set_shell_for_testing(fake_shell)
agent._set_run_command_for_testing(fake_run_command)

mock_mqtt.published = {}
agent.handle_system_upgrade(json.encode({
    id = "up-incompatible",
    url = "https://controller.invalid/fwdl",
    sha256 = FAKE_SHA256,
    size_bytes = 1024,
    target_version = "25.12.6",
}))

local up_compat = find_upgrade_response(mock_mqtt, "compat")
assert_true("incompatible image publishes a compat event", up_compat ~= nil)
local up_compat_apply = find_upgrade_response(mock_mqtt, "apply")
assert_true("incompatible image aborts with an apply event", up_compat_apply ~= nil and up_compat_apply.error and up_compat_apply.error:match("incompatible") ~= nil)
assert_eq("incompatible image aborts release the config lock", false, agent.config_lock_exists())
assert_eq("incompatible image is removed from /tmp", false, file_exists("/tmp/firmware-upgrade.bin"))

agent._set_shell_for_testing(orig_shell)
agent._set_run_command_for_testing(orig_run_command)

-- Before flashing, the agent logs to the system log (via `logger`, visible in `logread -f`).
-- Exercises the full path past the compatibility check; the final sysupgrade is mocked to return
-- (a real one reboots).
local syslog_calls = {}
local function flash_shell(cmd, timeout)
    table.insert(syslog_calls, cmd)
    if cmd:find("df -Pk /tmp", 1, true) then
        return 0, "Filesystem 1024-blocks Used Available Capacity Mounted on\ntmpfs 1000000 1000 999000 1% /tmp"
    end
    if cmd:find("sha256sum", 1, true) then
        return 0, FAKE_SHA256 .. "  /tmp/firmware-upgrade.bin"
    end
    return 0, "ok"
end
local function flash_run_command(cmd_str)
    if cmd_str:find("curl", 1, true) then
        write_file("/tmp/firmware-upgrade.bin", "fake firmware image")
        return "downloaded", 0
    end
    if cmd_str:find("sysupgrade -T", 1, true) then
        return "", 0
    end
    return "", 0
end
agent._set_shell_for_testing(flash_shell)
agent._set_run_command_for_testing(flash_run_command)

mock_mqtt.published = {}
agent.handle_system_upgrade(json.encode({
    id = "up-flash",
    url = "https://controller.invalid/fwdl/tok",
    sha256 = FAKE_SHA256,
    size_bytes = 1024,
    target_version = "25.12.6",
}))

local logger_call
for _, cmd in ipairs(syslog_calls) do
    if cmd:find("logger", 1, true) then
        logger_call = cmd
    end
end
assert_true("the agent logs to syslog before flashing", logger_call ~= nil)
assert_true("the syslog message names the target version", logger_call and logger_call:find("25.12.6", 1, true) ~= nil)
assert_true("the syslog message says a reboot is coming", logger_call and logger_call:find("device will reboot", 1, true) ~= nil)

-- Before flashing, the agent frees RAM first (apk can be OOM-killed on a
-- RAM-starved device), then upgrades the core (bootstrap) if a newer version is
-- available - so the kept post-flash reinstall script is current.
local core_idx, ram_idx
for i, cmd in ipairs(syslog_calls) do
    if cmd:find("apk upgrade controller-agent-bootstrap", 1, true) then core_idx = i end
    if cmd == "/usr/sbin/controller-agent-bootstrap.sh free-ram" then ram_idx = i end
end
assert_true("the firmware upgrade frees RAM before upgrading the core", core_idx ~= nil and ram_idx ~= nil and ram_idx < core_idx)

agent._set_shell_for_testing(orig_shell)
agent._set_run_command_for_testing(orig_run_command)

-- preflight_repo_script is self-contained and checks reachability + availability.
local pfs = agent.preflight_repo_script()
assert_true("preflight script checks the repo file", pfs:match("repositories%.d/controller%-agent%.list") ~= nil)
assert_true("preflight script refreshes the index", pfs:match("apk update") ~= nil)
assert_true("preflight script checks package availability", pfs:match("apk list controller%-agent") ~= nil)

-- RAM helpers delegate to the bootstrap script's free-ram / restore-ram modes
local ram_orig_shell = agent.shell
local ram_calls = {}
local function ram_shell(cmd, timeout)
    table.insert(ram_calls, cmd)
    return 0, ""
end
agent._set_shell_for_testing(ram_shell)
agent.stop_ram_heavy_services()
agent.restore_ram_heavy_services()
agent._set_shell_for_testing(ram_orig_shell)
assert_eq("stop RAM calls the bootstrap free-ram helper", "/usr/sbin/controller-agent-bootstrap.sh free-ram", ram_calls[1])
assert_eq("restore RAM calls the bootstrap restore-ram helper", "/usr/sbin/controller-agent-bootstrap.sh restore-ram", ram_calls[2])

-- -------------------------------------------------------------
-- 9. Post-Reboot Recovery Tests
-- -------------------------------------------------------------
agent._set_ubus_conn_for_testing(make_ubus_mock(30))
assert_eq("check_system_reboot is true right after boot", true, agent.check_system_reboot())

agent._set_ubus_conn_for_testing(make_ubus_mock(5000))
assert_eq("check_system_reboot is false once uptime is high", false, agent.check_system_reboot())

mock_mqtt.published = {}
agent.register_task("generic", "leftover-1", json.encode({ id = "leftover-1", task = "echo x" }))
agent.handle_leftover_generic_task("leftover-1", true)
assert_true("leftover generic task reports an end event after reboot", find_task_response(mock_mqtt, "end") ~= nil)
assert_eq("leftover generic task cleans up its task file", nil, io.open("/etc/controller-agent/tasks/generic_leftover-1", "r"))

-- handle_leftover_config_task: files already match -> clean recovery, no crash on result_apply
mock_mqtt.published = {}
local leftover_target = "/tmp/leftover_cfg_target.conf"
local ltf = io.open(leftover_target, "w"); ltf:write("already-applied"); ltf:close()
agent.register_task("config", "leftover-cfg-1", json.encode({
    id = "leftover-cfg-1",
    files = { [leftover_target] = "already-applied" },
    apply = { "true" },
    verify = { "true" },
}))
agent._set_ubus_conn_for_testing(make_ubus_mock(10))
agent.handle_leftover_config_task("leftover-cfg-1", "config_leftover-cfg-1", true)

local leftover_cfg_end = find_config_response(mock_mqtt, "end")
assert_true("leftover config task reports an end event", leftover_cfg_end ~= nil)
assert_eq("leftover config task reports no rollback needed", nil, leftover_cfg_end and leftover_cfg_end.rollback_success)
os.remove(leftover_target)

-- -------------------------------------------------------------
-- 10. check_and_process_leftover_tasks Integration Test
-- -------------------------------------------------------------
mock_mqtt.published = {}
agent._set_ubus_conn_for_testing(make_ubus_mock(10))
agent.register_task("generic", "auto-1", json.encode({ id = "auto-1", task = "echo hi" }))
agent.check_and_process_leftover_tasks()
assert_eq("check_and_process_leftover_tasks processes and cleans up leftover files", nil, io.open("/etc/controller-agent/tasks/generic_auto-1", "r"))

-- -------------------------------------------------------------
-- 11. Task Scheduler / Concurrency Tests
-- -------------------------------------------------------------
mock_mqtt.published = {}
for i = 1, agent.MAX_CONCURRENT_GENERIC_TASKS + 2 do
    agent.dispatch_generic_task(json.encode({ id = "sched-" .. i, task = "sleep 1", triggers = { "end" } }))
end
assert_eq("dispatch respects the concurrency cap", agent.MAX_CONCURRENT_GENERIC_TASKS, agent.get_active_task_count("generic"))
assert_eq("excess generic tasks are queued instead of run immediately", 2, agent.get_pending_generic_count())

local generic_drained = wait_until(function()
    return agent.get_active_task_count("generic") == 0 and agent.get_pending_generic_count() == 0
end, 20)
assert_true("scheduler eventually drains all queued generic tasks", generic_drained)

local finished_count = 0
for _, m in ipairs(mock_mqtt.published) do
    if m.topic:match("/tx/task_response$") then
        local d = json.decode(m.payload)
        if d and d.trigger == "end" then finished_count = finished_count + 1 end
    end
end
assert_eq("every dispatched generic task eventually completes", agent.MAX_CONCURRENT_GENERIC_TASKS + 2, finished_count)

-- Config-updates dispatched concurrently must still never run in parallel
mock_mqtt.published = {}
agent.dispatch_config_update(json.encode({
    id = "sched-cfg-a", files = { ["/tmp/sched_cfg_a.conf"] = "content-a" }, apply = { "true" }, verify = { "true" },
}))
agent.dispatch_config_update(json.encode({
    id = "sched-cfg-b", files = { ["/tmp/sched_cfg_b.conf"] = "content-b" }, apply = { "true" }, verify = { "true" },
}))

local config_drained = wait_until(function() return agent.get_active_task_count("config") == 0 end, 40)
assert_true("scheduler eventually finishes both dispatched config-updates", config_drained)

local locked_count, ok_count = 0, 0
for _, m in ipairs(mock_mqtt.published) do
    if m.topic:match("/tx/config_response$") then
        local d = json.decode(m.payload)
        if d and d.event == "end" then
            if d.error and d.error:match("locked") then
                locked_count = locked_count + 1
            else
                ok_count = ok_count + 1
            end
        end
    end
end
assert_eq("exactly one concurrently-dispatched config-update is rejected", 1, locked_count)
assert_eq("exactly one concurrently-dispatched config-update succeeds", 1, ok_count)

os.remove("/tmp/sched_cfg_a.conf")
os.remove("/tmp/sched_cfg_b.conf")

-- -------------------------------------------------------------
-- 12. Output cap (MAX_TASK_OUTPUT_BYTES): a command's output is read only up to the limit
-- -------------------------------------------------------------
assert_eq("MAX_TASK_OUTPUT_BYTES defaults to 64 KiB", 64 * 1024, agent.MAX_TASK_OUTPUT_BYTES)

local cut, original = agent.truncate_output(string.rep("a", 10))
assert_eq("truncate_output leaves a short string alone", 10, #cut)
assert_eq("... and reports no original size", nil, original)

agent._set_max_output_for_testing(5)
local cut2, orig2 = agent.truncate_output("ééééé") -- 10 bytes, each é is 2 bytes
assert_eq("truncate_output never splits a UTF-8 character (cut at 5 backs off to 4)", 4, #cut2)
assert_eq("... the kept part is valid UTF-8", true, utf8.len(cut2) ~= nil)
assert_eq("... and the original size is reported", 10, orig2)
local cut3 = agent.truncate_output("abcdefgh")
assert_eq("ASCII is cut exactly at the limit", "abcde", cut3)

agent._set_max_output_for_testing(100)
local out100, rc100, size100 = agent.run_command("head -c 500 /dev/zero | tr '\\0' 'a'")
assert_eq("a command's output is cut to the limit", 100, #out100)
assert_eq("the command's exit code is still reported", 0, rc100)
assert_eq("the original size is reported", 500, size100)

agent._set_max_output_for_testing(agent.MAX_TASK_OUTPUT_BYTES)
local big_out, _, big_size = agent.run_command("head -c 5000000 /dev/zero | tr '\\0' 'x'")
assert_eq("5 MB of output: only 64 KiB is kept in memory", 64 * 1024, #big_out)
assert_eq("5 MB of output: the real size is reported", 5000000, big_size)

-- a long-running command with a big output: /tmp must not fill up, the command must not be killed
do
    local peak, done = 0, false
    eco.run(function()
        while not done do
            for name in require("eco.file").dir("/tmp") do
                if name:match("^agent%-.*%.out$") then
                    local st = require("eco.file").stat("/tmp/" .. name)
                    if st and st.size > peak then peak = st.size end
                end
            end
            eco.sleep(0.05)
        end
    end)
    agent._set_max_output_for_testing(1000)
    -- 6 x 400 KB over ~6 s (busybox sleep takes whole seconds), then a tail line that must not
    -- be kept
    local slow_out, slow_rc, slow_size = agent.run_command(
        "i=0; while [ $i -lt 6 ]; do head -c 400000 /dev/zero | tr '\\0' 's'; sleep 1; i=$((i+1)); done; echo; echo finished")
    done = true
    agent._set_max_output_for_testing(agent.MAX_TASK_OUTPUT_BYTES)
    assert_eq("a long-running command with a huge output finishes normally (not killed)", 0, slow_rc)
    assert_eq("... its kept output is the head, cut to the limit", string.rep("s", 1000), slow_out)
    assert_true("... /tmp never held much more than ~1 s of its output (peak " .. peak .. " bytes of 2.4 MB)", peak > 0 and peak <= 1000000)
    assert_true("... the reported size is about the full output (" .. tostring(slow_size) .. ")", (slow_size or 0) > 2000000)
end

assert_eq("trim removes leading and trailing whitespace", "a b", agent.trim(" \n\ta b \r\n"))
assert_eq("trim of only whitespace is empty", "", agent.trim(" \n "))
assert_eq("trim leaves inner whitespace alone", "a\n\nb", agent.trim("a\n\nb"))

mock_mqtt.published = {}
agent._set_max_output_for_testing(50)
agent.handle_generic_task(json.encode({ id = "cap-1", task = "head -c 400 /dev/zero | tr '\\0' 'z'", triggers = { "end" } }))
local cap_end = find_task_response(mock_mqtt, "end")
assert_eq("generic task response: result is cut to the limit", 50, cap_end and #cap_end.result)
assert_eq("generic task response: carries truncated = true", true, cap_end and cap_end.truncated)
assert_eq("generic task response: carries the original size", 400, cap_end and cap_end.result_size)

mock_mqtt.published = {}
agent.handle_generic_task(json.encode({ id = "cap-2", task = "echo short", triggers = { "end" } }))
local short_end = find_task_response(mock_mqtt, "end")
assert_eq("a short result has no truncated field", nil, short_end and short_end.truncated)
assert_eq("a short result has no result_size field", nil, short_end and short_end.result_size)

local seq_ok, seq_res = agent.execute_command_sequence({ "head -c 300 /dev/zero | tr '\\0' 'q'" })
assert_true("config command output is cut too", seq_ok and #seq_res[2] < 300)
assert_true("... and the cut is marked in the text (these travel as plain strings)", seq_res[2]:match("%[output truncated: 300 bytes total%]") ~= nil)
agent._set_max_output_for_testing(agent.MAX_TASK_OUTPUT_BYTES)

-- -------------------------------------------------------------
-- 13. Persisted end-events: written to disk until the broker acknowledged them
-- -------------------------------------------------------------
local TASKS = "/etc/controller-agent/tasks/"

-- persist = true: the end-event is written, and removed only after the ack
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.handle_generic_task(json.encode({ id = "pe-1", task = "echo done", triggers = { "end" }, persist = true }))
assert_true("persisted generic task: end-event file exists before the ack", file_exists(TASKS .. "end_generic_pe-1"))
assert_eq("persisted generic task: the task file itself is gone (it finished)", nil, read_file(TASKS .. "generic_pe-1"))
local ef = read_file(TASKS .. "end_generic_pe-1") or ""
assert_eq("end-event file starts with the topic suffix", "/tx/task_response", ef:match("^([^\n]*)\n"))
assert_true("end-event file holds the payload", ef:match('"trigger":"end"') ~= nil)
mock_mqtt:ack_all()
assert_eq("persisted generic task: end-event file is removed once acknowledged", nil, read_file(TASKS .. "end_generic_pe-1"))

-- no persist: nothing is written (the monitoring tasks would otherwise wear the flash)
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.handle_generic_task(json.encode({ id = "pe-2", task = "echo done", triggers = { "end" } }))
assert_eq("non-persisted generic task: no end-event file is ever written", nil, read_file(TASKS .. "end_generic_pe-2"))
assert_eq("non-persisted generic task: no ack callback is registered", 0, #mock_mqtt.pending_acks)

-- config updates always persist their end-event
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
local pe_target = "/tmp/cfg_target_pe.conf"
local pef = io.open(pe_target, "w"); pef:write("before"); pef:close()
agent.handle_config_update(json.encode({ id = "pe-cfg", files = { [pe_target] = "after" }, apply = { "true" }, verify = { "true" } }))
assert_true("config update: end-event file exists before the ack", file_exists(TASKS .. "end_config_pe-cfg"))
assert_eq("config update: the lock is already released (the ack does not hold it)", false, agent.config_lock_exists())
assert_eq("config update: the task file is gone", nil, read_file(TASKS .. "config_pe-cfg"))
mock_mqtt:ack_all()
assert_eq("config update: end-event file removed once acknowledged", nil, read_file(TASKS .. "end_config_pe-cfg"))
os.remove(pe_target)

-- replay after an agent restart: files this process did NOT create are re-sent
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
local old = io.open(TASKS .. "end_generic_from-previous-process", "w")
old:write("/tx/task_response\n", json.encode({ id = "from-previous-process", trigger = "end", result = "x", rc = 0 }))
old:close()
agent.replay_pending_end_events()
local replayed = find_task_response(mock_mqtt, "end")
assert_true("a previous process's unacknowledged end-event is re-sent", replayed ~= nil and replayed.id == "from-previous-process")
assert_true("... on the right topic", mock_mqtt.published[1] and mock_mqtt.published[1].topic:match("/tx/task_response$") ~= nil)
assert_true("... and the file stays until it is acknowledged", file_exists(TASKS .. "end_generic_from-previous-process"))
mock_mqtt:ack_all()
assert_eq("... then it is removed", nil, read_file(TASKS .. "end_generic_from-previous-process"))

-- an end-event still in flight in THIS process is not replayed (the mqtt module retries it)
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.handle_generic_task(json.encode({ id = "pe-3", task = "echo done", triggers = { "end" }, persist = true }))
local before_replay = #mock_mqtt.published
agent.replay_pending_end_events()
assert_eq("an in-flight end-event of this process is not sent twice", before_replay, #mock_mqtt.published)
mock_mqtt:ack_all()

-- garbage files do not crash the replay and are cleaned up
local junk = io.open(TASKS .. "end_generic_junk", "w"); junk:write("no newline here"); junk:close()
agent.replay_pending_end_events()
assert_eq("an unreadable end-event file is removed", nil, read_file(TASKS .. "end_generic_junk"))

-- -------------------------------------------------------------
-- 14. Message shapes: empty lists are left out, ids stay strings
-- -------------------------------------------------------------
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
local nl_target = "/tmp/cfg_target_nolists.conf"
local nlf = io.open(nl_target, "w"); nlf:write("a"); nlf:close()
agent.handle_config_update(json.encode({ id = "nolists", files = { [nl_target] = "b" } })) -- no apply/verify commands at all
local nl_end = find_config_response(mock_mqtt, "end")
assert_true("end-event with no commands is published", nl_end ~= nil)
assert_eq("no apply commands: result_apply is absent, not {}", nil, nl_end and nl_end.result_apply)
assert_eq("no verify commands: result_verify is absent, not {}", nil, nl_end and nl_end.result_verify)
assert_eq("no rollback: result_rollback is absent, not {}", nil, nl_end and nl_end.result_rollback)
assert_true("changed files are still listed (non-empty list)", nl_end and nl_end.changed and nl_end.changed[1] == nl_target)
local raw_end
for _, m in ipairs(mock_mqtt.published) do if m.topic:match("/tx/config_response$") and m.payload:match('"event":"end"') then raw_end = m.payload end end
assert_true("the raw payload never contains an empty object where a list belongs", raw_end ~= nil and not raw_end:find("{}", 1, true))
mock_mqtt:ack_all()
os.remove(nl_target)

mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.register_task("generic", "12345678", json.encode({ id = "12345678", task = "echo x" }))
agent.handle_leftover_generic_task("12345678", true)
local numeric_end
for _, m in ipairs(mock_mqtt.published) do numeric_end = json.decode(m.payload) end
assert_eq("an all-digit task id stays a STRING in the leftover end-event (the backend's id field is a string)", "string", type(numeric_end and numeric_end.id))
assert_eq("... with its value intact", "12345678", numeric_end and numeric_end.id)
mock_mqtt:ack_all()

-- -------------------------------------------------------------
-- 15. MQTT callbacks + heartbeat payload
-- -------------------------------------------------------------
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/task", json.encode({ id = "route-1", task = "echo routed", triggers = { "end" } }))
assert_true("rx/task is routed to the generic task handler",
    wait_until(function() return find_task_response(mock_mqtt, "end") ~= nil end, 10))
assert_true("... which ran the command", (find_task_response(mock_mqtt, "end").result or ""):match("routed") ~= nil)
wait_until(function() return agent.get_active_task_count("generic") == 0 end, 10)

mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
local route_target = "/tmp/cfg_target_route.conf"
agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/config", json.encode({
    id = "route-2", files = { [route_target] = "routed" }, apply = { "true" }, verify = { "true" } }))
assert_true("rx/config is routed to the config-update handler",
    wait_until(function() return find_config_response(mock_mqtt, "end") ~= nil end, 30))
wait_until(function() return agent.get_active_task_count("config") == 0 end, 10)
mock_mqtt:ack_all()
os.remove(route_target)

mock_mqtt.published = {}
agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/unknown", "{}")
eco.sleep(0.3)
assert_eq("a message on any other topic is ignored", 0, #mock_mqtt.published)

-- connect callback: leftovers from a previous run are processed off the connection's coroutine
mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent._set_ubus_conn_for_testing(make_ubus_mock(5000))
agent.register_task("generic", "left-on-connect", json.encode({ id = "left-on-connect", task = "echo x" }))
agent.handle_mqtt_on_connect()
assert_true("the connect callback returns immediately and recovery runs in its own coroutine",
    wait_until(function() return read_file(TASKS .. "generic_left-on-connect") == nil end, 10))

agent._set_ubus_conn_for_testing({ call = function() return { uptime = 4711, mem = { total = 1048576, free = 524288 } } end })
local hb = json.decode(agent.heartbeat_payload() or "")
assert_eq("heartbeat type", "heartbeat", hb and hb.type)
assert_eq("heartbeat uptime stays an integer", "integer", math.type(hb and hb.uptime))
assert_eq("heartbeat uptime", 4711, hb and hb.uptime)
assert_eq("heartbeat mem.total", 1048576, hb and hb.mem and hb.mem.total)
assert_eq("heartbeat mem_rss_anon_kb is an integer (from /proc/self/status)", "integer", math.type(hb and hb.mem_rss_anon_kb))
assert_true("... and plausible", (hb and hb.mem_rss_anon_kb or 0) > 0)
assert_eq("heartbeat mem_lua_kb is an integer", "integer", math.type(hb and hb.mem_lua_kb))
assert_true("... and plausible", (hb and hb.mem_lua_kb or 0) > 0)

-- package version: nil until set (startup reads it from the version file), reported as `v` once known
assert_eq("no version set: `v` is left out", nil, hb and hb.v)
agent._set_version_for_testing("1.1.0")
local hbv = json.decode(agent.heartbeat_payload() or "")
assert_eq("the heartbeat reports the package version", "1.1.0", hbv and hbv.v)
agent._set_version_for_testing(nil)

-- bootstrap version: nil until set (startup reads it from the bootstrap version file), reported as `bv` once known
assert_eq("no bootstrap version set: `bv` is left out", nil, hb and hb.bv)
agent._set_bootstrap_version_for_testing("1.0.0")
local hbbv = json.decode(agent.heartbeat_payload() or "")
assert_eq("the heartbeat reports the bootstrap version", "1.0.0", hbbv and hbbv.bv)
agent._set_bootstrap_version_for_testing(nil)

-- firmware version: nil until set (startup reads `ubus call system board`), reported as `fw` once known
assert_eq("no firmware version set: `fw` is left out", nil, hb and hb.fw)
agent._set_firmware_version_for_testing("25.12.6")
local hbfw = json.decode(agent.heartbeat_payload() or "")
assert_eq("the heartbeat reports the firmware version", "25.12.6", hbfw and hbfw.fw)
agent._set_firmware_version_for_testing(nil)

local version_file = "/tmp/agent_test_version"
write_file(version_file, "1.2.3\n")
assert_eq("version file is read and trimmed", "1.2.3", agent.read_package_version(version_file))
os.remove(version_file)
assert_eq("missing version file: nil", nil, agent.read_package_version("/nonexistent/version"))

local status_file = "/tmp/agent_test_proc_status"
write_file(status_file, "Name:\tlua\nVmRSS:\t   4096 kB\nRssAnon:\t    1234 kB\nRssFile:\t 2862 kB\n")
assert_eq("RssAnon is parsed from a status file", 1234, agent.read_rss_anon_kb(status_file))
write_file(status_file, "Name:\tlua\n")
assert_eq("no RssAnon line: nil (the field is left out)", nil, agent.read_rss_anon_kb(status_file))
os.remove(status_file)
assert_eq("unreadable status file: nil", nil, agent.read_rss_anon_kb("/nonexistent/status"))
agent._set_ubus_conn_for_testing({ call = function() return nil end })
assert_eq("no ubus answer: no heartbeat (the module skips it)", nil, agent.heartbeat_payload())

-- -------------------------------------------------------------
-- 16. Concurrent shell commands must not stall or come back wrong. Regression test for a
--     lua-eco 3.x bug: a child's exit notification is lost when its stdout is read before
--     wait(), so ~15% of concurrent commands stalled until their timeout (see shell()).
-- -------------------------------------------------------------
do
    local workers, rounds = 10, 15
    local finished, wrong = 0, 0
    local started = os.time()
    for _ = 1, workers do
        eco.run(function()
            for _ = 1, rounds do
                local rc, out = agent.shell("echo hi")
                if rc ~= 0 or not out:match("hi") then wrong = wrong + 1 end
            end
            finished = finished + 1
        end)
    end
    wait_until(function() return finished == workers end, 30)
    assert_eq("concurrent shell(): every worker finished", workers, finished)
    assert_eq("concurrent shell(): every command returned its output with rc 0", 0, wrong)
    assert_true("concurrent shell(): no command stalled until its timeout (150 commands in < 15s)", os.time() - started < 15)
end

-- -------------------------------------------------------------
-- 17. GC tuning: incremental mode at startup, full collect after large results and config updates
-- -------------------------------------------------------------
agent.configure_gc()
assert_eq("configure_gc leaves the collector in incremental mode", "incremental", collectgarbage("incremental"))

local gc_runs = 0
agent._set_full_gc_for_testing(function() gc_runs = gc_runs + 1 end)
agent._set_max_output_for_testing(agent.MAX_TASK_OUTPUT_BYTES)

mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.dispatch_generic_task(json.encode({ id = "gc-small", task = "echo small", triggers = { "end" } }))
wait_until(function() return agent.get_active_task_count("generic") == 0 and find_task_response(mock_mqtt, "end") ~= nil end, 10)
assert_eq("a small task result triggers no full collect", 0, gc_runs)

mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
agent.dispatch_generic_task(json.encode({ id = "gc-large", task = "head -c 20000 /dev/zero | tr '\\0' 'x'", triggers = { "end" } }))
wait_until(function() return agent.get_active_task_count("generic") == 0 and find_task_response(mock_mqtt, "end") ~= nil end, 10)
assert_eq("a task result > 16 KiB triggers one full collect", 1, gc_runs)

mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
local gc_target = "/tmp/cfg_target_gc.conf"
agent.dispatch_config_update(json.encode({ id = "gc-cfg", files = { [gc_target] = "gc" }, apply = { "true" }, verify = { "true" } }))
wait_until(function() return agent.get_active_task_count("config") == 0 and find_config_response(mock_mqtt, "end") ~= nil end, 30)
assert_eq("every config update ends with a full collect", 2, gc_runs)
mock_mqtt:ack_all()
os.remove(gc_target)
agent._set_full_gc_for_testing(function() collectgarbage("collect") end)

-- -------------------------------------------------------------
-- 18. Debug flag: short receive log by default, full payloads and responses only with debug on
-- -------------------------------------------------------------
do
    local lines = {}
    local real_print = print
    local function capture(fn)
        lines = {}
        print = function(...) lines[#lines + 1] = table.concat({ ... }, " ") end
        local ok, err = pcall(fn)
        print = real_print
        assert(ok, err)
        return table.concat(lines, "\n")
    end
    -- literal, like the server sends it: Go encodes "id" first, cjson's key order is undefined
    local secret_task = '{"id":"dbg-1","task":"echo wifi-key-secret","triggers":["end"]}'

    mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
    local log = capture(function()
        agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/task", secret_task)
        wait_until(function() return agent.get_active_task_count("generic") == 0 and find_task_response(mock_mqtt, "end") ~= nil end, 10)
    end)
    assert_true("debug off: the receive log names topic, id and size",
        log:find("Received task on openwrt/test-connect-id/rx/task: id=dbg-1 (" .. #secret_task .. " bytes)", 1, true) ~= nil)
    assert_true("debug off: the payload is never logged", log:find("wifi-key-secret", 1, true) == nil)
    assert_true("debug off: responses are not logged", log:find("Sending on topic", 1, true) == nil)

    log = capture(function() agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/unknown", "not json") end)
    assert_true("debug off: a payload without a leading id logs id=?", log:find("id=? (8 bytes)", 1, true) ~= nil)

    agent._set_debug_for_testing(true)
    mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
    log = capture(function()
        agent.handle_mqtt_on_message("openwrt/test-connect-id/rx/task", secret_task)
        wait_until(function() return agent.get_active_task_count("generic") == 0 and find_task_response(mock_mqtt, "end") ~= nil end, 10)
    end)
    assert_true("debug on: the full inbound payload is logged", log:find(secret_task, 1, true) ~= nil)
    assert_true("debug on: the outgoing end-event is logged",
        log:find('Sending on topic [/tx/task_response]: ', 1, true) ~= nil and log:find('"trigger":"end"', 1, true) ~= nil)

    agent._set_ubus_conn_for_testing({ call = function() return { uptime = 1, mem = {} } end })
    log = capture(function() agent.heartbeat_payload() end)
    assert_eq("debug on: heartbeats are not logged", "", log)
    agent._set_debug_for_testing(false)
    mock_mqtt:ack_all()
end

-- -------------------------------------------------------------
-- 19. Low-memory profile: two thresholds (hysteresis), limits from one table per profile
-- -------------------------------------------------------------
do
    local meminfo = "/tmp/agent_test_meminfo"
    write_file(meminfo, "MemTotal:  60000 kB\nMemFree:  9000 kB\nMemAvailable:   12345 kB\n")
    assert_eq("MemAvailable is parsed from meminfo", 12345, agent.read_mem_available_kb(meminfo))
    write_file(meminfo, "MemTotal:  60000 kB\n")
    assert_eq("no MemAvailable line: nil", nil, agent.read_mem_available_kb(meminfo))
    os.remove(meminfo)
    assert_true("the real /proc/meminfo is readable", (agent.read_mem_available_kb() or 0) > 0)

    agent._set_max_output_for_testing(nil)
    mock_mqtt.limits = nil
    agent.update_memory_state(100000)
    assert_eq("starts in the normal profile", "normal", agent.get_profile())
    agent.update_memory_state(20000)
    assert_eq("between the thresholds: unchanged (normal)", "normal", agent.get_profile())
    assert_eq("no switch: the MQTT limits are not touched", nil, mock_mqtt.limits)
    agent.update_memory_state(nil)
    assert_eq("an unreadable value changes nothing", "normal", agent.get_profile())

    agent.update_memory_state(15000)
    assert_eq("below 16 MB: low", "low", agent.get_profile())
    assert_eq("... the MQTT outbox shrinks to 50 messages / 64 KiB", "50/65536",
        mock_mqtt.limits and (mock_mqtt.limits[1] .. "/" .. mock_mqtt.limits[2]))
    assert_eq("... the output limit drops to 16 KiB", 16 * 1024, agent.output_limit())
    agent._set_ubus_conn_for_testing({ call = function() return { uptime = 1, mem = {} } end })
    assert_eq("the heartbeat reports the profile", "low", json.decode(agent.heartbeat_payload()).profile)
    agent._set_max_output_for_testing(1000)
    assert_eq("an output limit set in UCI wins in the low profile too", 1000, agent.output_limit())
    agent._set_max_output_for_testing(nil)

    agent.update_memory_state(20000)
    assert_eq("between the thresholds: unchanged (low)", "low", agent.get_profile())

    -- concurrency 1, a full collect after every task
    local gc_runs = 0
    agent._set_full_gc_for_testing(function() gc_runs = gc_runs + 1 end)
    mock_mqtt.published, mock_mqtt.pending_acks = {}, {}
    for i = 1, 3 do
        agent.dispatch_generic_task(json.encode({ id = "low-" .. i, task = "sleep 2", triggers = { "end" } }))
    end
    assert_eq("low profile: only one generic task runs at a time", 1, agent.get_active_task_count("generic"))
    assert_eq("... the others wait in the queue", 2, agent.get_pending_generic_count())

    agent.update_memory_state(30000)
    assert_eq("above 24 MB: normal again", "normal", agent.get_profile())
    assert_eq("... the MQTT outbox gets its normal limits back", "200/262144",
        mock_mqtt.limits and (mock_mqtt.limits[1] .. "/" .. mock_mqtt.limits[2]))
    assert_eq("... the output limit is 64 KiB again", 64 * 1024, agent.output_limit())
    assert_eq("... and the waiting tasks start right away", 3, agent.get_active_task_count("generic"))
    wait_until(function() return agent.get_active_task_count("generic") == 0 end, 15)
    assert_eq("the task that ran in the low profile got a full collect, the others not", 1, gc_runs)
    agent._set_full_gc_for_testing(function() collectgarbage("collect") end)
    agent._set_max_output_for_testing(agent.MAX_TASK_OUTPUT_BYTES)
    mock_mqtt:ack_all()
end

-- Summary
local summary_color = tests_failed > 0 and COLOR_RED or COLOR_GREEN
print(string.format("\n%s=== Test Results: %d Passed, %d Failed ===%s", summary_color, tests_passed, tests_failed, COLOR_RESET))
if tests_failed > 0 then
    os.exit(1)
else
    os.exit(0)
end
end) -- eco.run
