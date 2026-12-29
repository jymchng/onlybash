package runtime

// runFrom says in the event log of a conversation what only the list of
// conversations has otherwise, so that the list can be rebuilt from the
// conversations' folders (card #493).
func runFrom(cfg *Config) map[string]any {
	t := cfg.Task
	if t == nil {
		return nil
	}
	from := map[string]any{}
	add := func(name, v string) {
		if v != "" {
			from[name] = v
		}
	}
	add("project_dir", t.Metadata["project_dir"])
	add("parent_task_id", t.ParentTaskID)
	add("workflow_run_id", t.Metadata["workflow_run_id"])
	add("no_session_persistence", t.Metadata["no_session_persistence"])
	if cfg.Session != nil {
		add("provider", cfg.Session.Provider)
		add("model", cfg.Session.Model)
	}
	if len(from) == 0 {
		return nil
	}
	return from
}
