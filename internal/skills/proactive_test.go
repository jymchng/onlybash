package skills

import "testing"

// Card #487: /proactive is /loop, unless the person has a skill of that name.
func TestProactiveIsLoop(t *testing.T) {
	if s, _, ok := Invoked(WithBundled(nil, nil), "/proactive 5m check"); !ok || s.Name != Proactive || s.Scope != ScopeBundled || !Loops("/proactive 5m check") {
		t.Errorf("%+v", s)
	}
	own := []Skill{{Name: Proactive, Scope: ScopeUser, UserInvocable: true}}
	if s, _, ok := Invoked(WithBundled(own, nil), "/proactive"); !ok || s.Scope != ScopeUser {
		t.Errorf("not the person's own: %+v", s)
	}
	for off, want := range map[string][2]bool{Loop: {false, false}, Proactive: {true, false}} {
		list := WithBundled(nil, map[string]string{off: ModeOff})
		loop, _ := Find(list, Loop)
		pro, _ := Find(list, Proactive)
		if loop.Enabled() != want[0] || pro.Enabled() != want[1] {
			t.Errorf("%s off: loop %v, proactive %v", off, loop.Enabled(), pro.Enabled())
		}
	}
}
