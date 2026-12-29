package model

import "strings"

// notForTalk are parts of the names of models that a provider lists beside
// those that hold a conversation: for vectors, sound, pictures and checks.
// They are kinds, not models, so the list does not age with each new one.
var notForTalk = []string{
	"embed", "rerank", "moderation", "guard",
	"whisper", "transcribe", "tts", "speech", "audio", "realtime",
	"dall-e", "image", "imagen", "sora", "veo-", "video",
	"babbage", "davinci",
}

// Converses reports whether a model of this name can be what a new
// conversation starts with. It is for the choice among those that a provider
// lists; who names a model gets it.
func Converses(id string) bool {
	id = strings.ToLower(id)
	for _, part := range notForTalk {
		if strings.Contains(id, part) {
			return false
		}
	}
	return true
}
