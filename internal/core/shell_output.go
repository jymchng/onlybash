package core

// MetaShellOutput is the task metadata key with the "!" commands that a person
// ran since the last prompt and that got no answer of their own
// (respondToBashCommands: false): a JSON list of texts, oldest first. The
// conversation gets each as an entry before the prompt.
const MetaShellOutput = "shell_output"
