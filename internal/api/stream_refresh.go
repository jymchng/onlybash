package api

import "time"

// taskRefresh is how often a stream reads the state of its task. While this
// server runs the task its last event ends the stream: with hundreds of turns,
// the streams asked the store more than the turns did (card #514).
func (s *Server) taskRefresh(taskID string) time.Duration {
	if s.TaskActive != nil && s.TaskActive(taskID) {
		return 5 * sseTaskRefreshInterval
	}
	return sseTaskRefreshInterval
}
