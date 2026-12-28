package config

import "testing"

// maxProseWidth takes whole numbers from 40; Claude Code ignores others, and a
// file with one is still read.
func TestMaxProseWidth(t *testing.T) {
	for value, want := range map[string]ProseWidth{"80": 80, "40": 40, "39": 0, "-1": 0, "80.5": 0, `"80"`: 0, "null": 0} {
		s := &Settings{}
		if err := decodeSettings([]byte(`{"theme":"light","maxProseWidth":`+value+`}`), s); err != nil || s.MaxProseWidth != want || s.Theme != "light" {
			t.Errorf("%s: %d, %v", value, s.MaxProseWidth, err)
		}
	}
	user := &Settings{ViewMode: "focus", MaxProseWidth: 90}
	no := false
	user.merge(&Settings{MaxProseWidth: 60, AutoScrollEnabled: &no, Verbose: &no})
	if user.ViewMode != "focus" || user.MaxProseWidth != 60 || user.AutoScrollEnabled == nil || user.Verbose == nil {
		t.Errorf("%+v", user)
	}
}
