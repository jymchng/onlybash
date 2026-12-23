package core

// MetaPastedImages is the task metadata key with the names, one per line, of
// the pictures a person pasted into the prompt. The files are in
// config.PastedImagesDir; the daemon takes them from there and deletes them
// (PRD-073).
const MetaPastedImages = "pasted_images"
