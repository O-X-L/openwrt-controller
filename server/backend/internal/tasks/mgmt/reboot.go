package tasks_mgmt

const (
	TASK_COMMAND_REBOOT = "reboot && sleep 30"
	// TASK_LABEL_REBOOT is what the WebUI shows. The command's `sleep 30` keeps the shell alive until
	// the reboot kills it, so the agent doesn't report finished early.
	TASK_LABEL_REBOOT = "reboot"
)
