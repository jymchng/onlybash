package server

// Reminders (card P13): schedules that the model of a conversation sets for
// it, /loop included. They run only while the conversation is open, as turns
// like the person's own, and one that ran for the last time is removed.

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/schedule"
	"github.com/jymchng/onlybash/internal/skills"
)

// maxReminders is how many one conversation may have, as in Claude Code.
const maxReminders = 50

// loopLife is how long a loop goes on.
const loopLife = core.ScheduleDefaultLife

// forkRemindKey is task metadata: this copy of a conversation (/subtask) is
// shown the tool reminder, since its requests must begin with the bytes of the
// conversation's own, but may not use it.
const forkRemindKey = "fork_reminder"

// reminders is what a run's tool reminder does, nil where there is none: only
// a conversation that a person can come back to has them.
func (h *scheduler) reminders(task *core.Task) func(context.Context, *runtime.Reminder) (map[string]any, error) {
	if h != nil && task.Metadata[forkRemindKey] == "true" && !envvar.Truthy(envvar.DisableCron) {
		return func(context.Context, *runtime.Reminder) (map[string]any, error) {
			return nil, errs.Errorf("a subagent has no reminders; leave them to the conversation")
		}
	}
	if h == nil || task.ParentTaskID != "" || task.Metadata[InteractiveKey] != "true" || task.Metadata[core.MetaWorkflowRunID] != "" || envvar.Truthy(envvar.DisableCron) {
		return nil
	}
	return func(ctx context.Context, r *runtime.Reminder) (map[string]any, error) {
		list, err := h.mine(ctx)
		if err != nil {
			return nil, err
		}
		own := slices.DeleteFunc(list, func(s *core.Schedule) bool {
			return s.Reminder == "" || s.SessionID != task.SessionID || s.Status == core.ScheduleEnded
		})
		in := core.ScheduleRequest{Prompt: r.Prompt, SessionID: task.SessionID, Reminder: core.ReminderSet,
			At: r.At, EverySeconds: r.EverySeconds, Daily: r.Daily, Weekly: r.Weekly,
			ModeCeiling: limitOfTurn(task), SkillsGrantNothing: task.Metadata[core.MetaSkillsGrantNothing] != ""}
		later := func() { in.At = h.clock.Now().Add(time.Duration(r.InSeconds) * time.Second).Format(time.RFC3339) }
		over := false
		switch r.Action {
		case "list":
			out := make([]map[string]any, 0, len(own))
			for _, s := range own {
				out = append(out, reminderLine(s))
			}
			return map[string]any{"reminders": out}, nil
		case "delete":
			if !slices.ContainsFunc(own, func(s *core.Schedule) bool { return s.ID == r.ID }) {
				return nil, errs.Errorf("this conversation has no reminder %q", r.ID)
			}
			return map[string]any{"deleted": r.ID}, h.Delete(ctx, r.ID)
		case "next":
			if r.Watch == "" && !skills.Loops(task.Input) {
				return nil, errs.Errorf("next is for a turn of /loop; use create")
			}
			if r.InSeconds < 60 || r.InSeconds > 3600 {
				return nil, errs.Errorf("in_seconds must be from 60 to 3600")
			}
			in.Prompt, in.Reminder = task.Input, core.ReminderWake
			now, life := h.clock.Now(), loopLife
			if r.Watch != "" {
				in.Prompt, life = r.Watch, watchLife
			}
			until := now.Add(life)
			if s, err := h.get(ctx, task.Metadata[core.MetaSchedule]); err == nil && s.ExpiresAt != nil {
				until = *s.ExpiresAt // it counts from when the person started it
			} else if r.Watch != "" && task.Metadata[core.MetaReminder] != "" {
				until = now // the person ended the watch during this turn
			}
			in.Expires = until.Format(time.RFC3339)
			over = r.Watch != "" && now.Add(time.Duration(r.InSeconds)*time.Second).After(until)
			later()
		case "stop":
			if r.Watch != "" { // a /loop goes on
				own = slices.DeleteFunc(own, func(s *core.Schedule) bool { return !strings.HasPrefix(s.Prompt, r.Watch) })
				if len(own) == 0 {
					return map[string]any{"watched": false}, nil
				}
			}
		case "create":
			if r.InSeconds > 0 {
				later()
			}
			if len(own) >= maxReminders {
				return nil, errs.Errorf("there are %d reminders already, the most there may be; delete one first", len(own))
			}
		default:
			return nil, errs.Errorf("unknown action %q", r.Action)
		}
		if r.Action != "create" { // one wake at a time
			for _, s := range own {
				if s.Reminder == core.ReminderWake {
					if err := h.Delete(ctx, s.ID); err != nil {
						return nil, err
					}
				}
			}
			if over {
				return map[string]any{"watch": "over: it was ended, or reached its time limit of seven days"}, nil
			}
			if r.Action == "stop" {
				return map[string]any{"loop": "ended", "watched": r.Watch != ""}, nil
			}
		}
		v, err := h.Create(ctx, in, false)
		if err != nil {
			return nil, err
		}
		return reminderLine(v.Schedule), nil
	}
}

func reminderLine(s *core.Schedule) map[string]any {
	return map[string]any{"id": s.ID, "when": s.When(), "next": schedule.Next(s), "prompt": capText(s.Prompt, 200)}
}

// open reports whether a terminal shows the session, or the agents hub lists
// it as one that works in the background: nothing else may cost money unseen.
// Its status does not tell: that is "stopped" after every turn, while stopping
// or closing the session takes it off the list.
func (h *scheduler) open(ctx context.Context, sessionID string) bool {
	return h.srv.seen(ctx, sessionID)
}

func (s *Server) seen(ctx context.Context, sessionID string) bool {
	if slices.Contains(s.API.Viewed(), sessionID) {
		return true
	}
	sess, err := s.Store.GetSession(ctx, sessionID)
	return err == nil && sess.Background
}

// told is s as a person is shown it: a reminder says when it only waits.
func (h *scheduler) told(ctx context.Context, s *core.Schedule) *core.Schedule {
	if s.Reminder != "" && s.Status == core.ScheduleActive && !h.open(ctx, s.SessionID) {
		s = s.Clone()
		s.StatusReason = "waits until its conversation is open"
	}
	return s
}

// skipClosed moves a reminder that is due past now while its conversation is
// closed: what it missed is not made up for. A terminal that connects again
// gets a minute.
func (h *scheduler) skipClosed(ctx context.Context, s *core.Schedule, now time.Time) (_ *core.Schedule, skipped bool) {
	if s.Reminder == "" || !envvar.Truthy(envvar.DisableCron) && h.open(ctx, s.SessionID) {
		return s, false
	}
	if now.Sub(*s.NextAt) < scheduleGrace {
		return s, true
	}
	next, ok := s.NextSlot(now, h.zone.now())
	if !ok {
		_ = h.Delete(ctx, s.ID)
		s = s.Clone()
		s.Status = core.ScheduleEnded
		return s, true
	}
	return h.amend(ctx, s, func(c *core.Schedule) bool { c.NextAt = &next; return true }), true
}

// limitOfTurn is the strictest mode that an agent's message, or what it follows
// from, gives a turn, "" for none: also one that is no limit yet, because the
// conversation is in no looser mode now.
func limitOfTurn(task *core.Task) core.PermissionMode {
	most, sender := core.PermissionMode(task.Metadata[metaModeCeiling]), core.PermissionMode(task.Metadata[metaSenderMode])
	if most == "" || sender == "" {
		return cmp.Or(most, sender)
	}
	return narrowMode(sender, most, "")
}

// keepLimits gives a reminder's task the limits that it was made under.
func keepLimits(t *core.Task, s *core.Schedule) {
	if s.ModeCeiling != "" {
		t.Metadata[metaModeCeiling] = string(s.ModeCeiling)
	}
	if s.SkillsGrantNothing {
		t.Metadata[core.MetaSkillsGrantNothing] = "true"
	}
}

// asOwnTurn makes a reminder's task one like last, the person's own newest.
func asOwnTurn(t, last *core.Task, id string) {
	meta := make(map[string]string, len(last.Metadata)+2)
	for k, v := range last.Metadata {
		if !slices.Contains(wakeDropped, k) {
			meta[k] = v
		}
	}
	meta[core.MetaSchedule], meta["message_from"], meta[core.MetaReminder] = id, id, "true"
	t.Metadata = meta
}

// untypedSkills has a prompt that no person typed start no skill of an MCP
// server: only their word takes the place of the question.
func untypedSkills(list []skills.Skill) {
	for i := range list {
		list[i].UserInvocable = list[i].UserInvocable && list[i].Remote == nil
	}
}

// reminderSkills are the skills a reminder's prompt may start: those that the
// model may start itself, /loop, and /ship and /steward, which say that they
// start only when typed.
func reminderSkills(list []skills.Skill) []skills.Skill {
	return slices.DeleteFunc(slices.Clone(list), func(s skills.Skill) bool {
		return !s.ListedToModel() && !(s.Scope == skills.ScopeBundled && (s.Name == skills.Loop || s.Name == skills.Proactive || s.Name == skills.Ship || s.Name == skills.Steward))
	})
}
