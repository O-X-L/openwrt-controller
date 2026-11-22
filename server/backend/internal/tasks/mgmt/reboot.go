package tasks_mgmt

const (
	TASK_COMMAND_REBOOT = "reboot && sleep 30"
	// TASK_LABEL_REBOOT is what the WebUI shows for a reboot task. The command
	// itself is an implementation detail - the `sleep 30` keeps the shell alive
	// until the reboot actually kills it, so the agent doesn't report the task
	// finished before the device goes down.
	TASK_LABEL_REBOOT = "reboot"
)
