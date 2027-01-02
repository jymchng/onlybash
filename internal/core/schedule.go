package core

// Schedules (PRD-063): a prompt that starts at a time or repeatedly.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// ScheduleStatus is a schedule's state.
type ScheduleStatus string

// Schedule states. An ended schedule never becomes active again.
const (
	ScheduleActive ScheduleStatus = "active"
	SchedulePaused ScheduleStatus = "paused"
	ScheduleEnded  ScheduleStatus = "ended"
)

// Outcomes of a schedule's run. A claimed run has its ids and its slot but
// may not have started yet.
const (
	ScheduleRunClaimed     = "claimed"
	ScheduleRunRunning     = "running"
	ScheduleRunCompleted   = "completed"
	ScheduleRunFailed      = "failed"
	ScheduleRunCancelled   = "cancelled"
	ScheduleRunInterrupted = "interrupted"
)

// MetaSchedule marks a task a schedule started; its value is the schedule's
// id. Only the daemon sets it.
const MetaSchedule = "schedule_id"

// MetaReminder marks the task of a reminder: its prompt is the model's own.
const MetaReminder = "reminder"

// MetaMainAgent is the metadata of a conversation's first task with the agent
// definition that the conversation runs as (--agent, the setting agent).
const MetaMainAgent = "main_agent"

// Kinds of Schedule.Reminder.
const (
	ReminderSet  = "set"  // the model created it
	ReminderWake = "wake" // the next turn of a /loop that sets its own pace
)

const (
	MaxSchedules         = 50
	MaxSchedulePrompt    = 32 << 10
	MaxScheduleRuns      = 20
	ScheduleMinEvery     = time.Minute
	ScheduleDefaultLife  = 30 * 24 * time.Hour
	scheduleTimeLayout   = "2006-01-02 15:04"
	maxScheduleName      = 100
	maxScheduleEverySecs = 10 * 366 * 24 * 3600
)

// ErrInvalidSchedule is a schedule that cannot be stored.
var ErrInvalidSchedule = errors.New("invalid schedule")

func badSchedule(format string, args ...any) error {
	return errs.Errorf("%w: %s", ErrInvalidSchedule, fmt.Sprintf(format, args...))
}

// Schedule starts Prompt at a time or repeatedly, in a new session of
// ProjectDir or in the existing session SessionID.
type Schedule struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Prompt string `json:"prompt"`

	// Exactly one of these says when. Daily and Weekly are in the daemon
	// machine's local time.
	At           *time.Time `json:"at,omitempty"`
	EverySeconds int64      `json:"every_seconds,omitempty"`
	Daily        string     `json:"daily,omitempty"`
	Weekly       string     `json:"weekly,omitempty"`

	SessionID  string `json:"session_id,omitempty"`
	ProjectDir string `json:"project_dir,omitempty"`

	// Reminder is set for one that the session's own model made. It runs
	// only while the session is open, and is gone after its last run.
	Reminder string `json:"reminder,omitempty"`
	// ModeCeiling and SkillsGrantNothing are the limits of the turn in which the
	// model made a reminder; its turns have them too.
	ModeCeiling        PermissionMode `json:"mode_ceiling,omitempty"`
	SkillsGrantNothing bool           `json:"skills_grant_nothing,omitempty"`

	// For new sessions only.
	Model          string         `json:"model,omitempty"`
	Effort         string         `json:"effort,omitempty"`
	PermissionMode PermissionMode `json:"permission_mode,omitempty"`
	Isolation      string         `json:"isolation,omitempty"`

	// Limits of each run; 0 is unlimited.
	MaxTurns   int     `json:"max_turns,omitempty"`
	MaxRuntime int     `json:"max_runtime,omitempty"`
	MaxBudget  float64 `json:"max_budget,omitempty"`

	Status       ScheduleStatus `json:"status"`
	StatusReason string         `json:"status_reason,omitempty"`
	// NextAt is the slot to run next, nil when there is none; ExpiresAt nil
	// means never.
	NextAt    *time.Time `json:"next_at,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	MachineID string     `json:"machine_id"`
	Version   int64      `json:"version"`
	// Failures counts failed runs in a row.
	Failures  int           `json:"failures,omitempty"`
	Runs      []ScheduleRun `json:"runs"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// ScheduleRun is one run, newest last in Schedule.Runs.
type ScheduleRun struct {
	Slot       time.Time  `json:"slot"`
	Manual     bool       `json:"manual,omitempty"`
	Missed     int        `json:"missed,omitempty"` // slots this run stands for that were due while it could not start
	SessionID  string     `json:"session_id"`
	TaskID     string     `json:"task_id"`
	Owner      string     `json:"owner,omitempty"` // the daemon process that claimed it
	Outcome    string     `json:"outcome"`
	Reason     string     `json:"reason,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Shells are the background commands it left running.
	Shells []string `json:"shells,omitempty"`
}

// Finished reports whether nothing more will happen to the run.
func (r ScheduleRun) Finished() bool {
	return r.Outcome != ScheduleRunClaimed && r.Outcome != ScheduleRunRunning
}

// Clone copies the schedule.
func (s *Schedule) Clone() *Schedule {
	c := *s
	c.At, c.NextAt, c.ExpiresAt = cloneTime(s.At), cloneTime(s.NextAt), cloneTime(s.ExpiresAt)
	c.Runs = make([]ScheduleRun, len(s.Runs))
	for i, r := range s.Runs {
		r.StartedAt, r.FinishedAt = cloneTime(r.StartedAt), cloneTime(r.FinishedAt)
		r.Shells = append([]string(nil), r.Shells...)
		c.Runs[i] = r
	}
	return &c
}

func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}

// LastRun is the newest run, nil before the first.
//
//go:noinline
func (s *Schedule) LastRun() *ScheduleRun {
	if len(s.Runs) == 0 {
		return nil
	}
	return &s.Runs[len(s.Runs)-1]
}

// AddRun appends a run, keeping the newest MaxScheduleRuns.
func (s *Schedule) AddRun(r ScheduleRun) {
	s.Runs = append(s.Runs, r)
	if over := len(s.Runs) - MaxScheduleRuns; over > 0 {
		s.Runs = append([]ScheduleRun(nil), s.Runs[over:]...)
	}
}

// Repeats reports whether the schedule has more than one slot.
func (s *Schedule) Repeats() bool { return s.At == nil }

// When describes the timing for people.
func (s *Schedule) When() string {
	switch {
	case s.At != nil:
		return "once at " + s.At.Local().Format(scheduleTimeLayout)
	case s.EverySeconds > 0:
		d := (time.Duration(s.EverySeconds) * time.Second).String()
		if strings.HasSuffix(d, "m0s") {
			d = strings.TrimSuffix(d, "0s")
		}
		if strings.HasSuffix(d, "h0m") {
			d = strings.TrimSuffix(d, "0m")
		}
		return "every " + d
	case s.Daily != "":
		return "daily at " + s.Daily
	}
	return "weekly on " + s.Weekly
}

// Next is the first slot after t, ok false when there is none. The calendar
// kinds go by the date in loc: an hour the clock repeats fires once, and one
// it skips fires at the time time.Date gives.
func (s *Schedule) Next(t time.Time, loc *time.Location) (time.Time, bool) {
	switch {
	case s.At != nil:
		return *s.At, s.At.After(t)
	case s.EverySeconds > 0:
		every := time.Duration(s.EverySeconds) * time.Second
		since := t.Sub(s.CreatedAt)
		n := int64(since / every)
		if since >= 0 || since%every == 0 { // before it was made only when the clock was set back
			n++
		}
		return s.CreatedAt.Add(time.Duration(n) * every), true
	}
	days, clock := [7]bool{true, true, true, true, true, true, true}, s.Daily
	if s.Weekly != "" {
		var err error
		if days, clock, err = parseWeekly(s.Weekly); err != nil {
			return time.Time{}, false
		}
	}
	h, m, err := parseTimeOfDay(clock)
	if err != nil {
		return time.Time{}, false
	}
	y, mo, d := t.In(loc).Date()
	for i := 0; i <= 8; i++ {
		// Noon names the date safely in every zone.
		if !days[time.Date(y, mo, d+i, 12, 0, 0, 0, loc).Weekday()] {
			continue
		}
		if slot := time.Date(y, mo, d+i, h, m, 0, 0, loc); slot.After(t) {
			return slot.UTC(), true
		}
	}
	return time.Time{}, false
}

// Due lists what NextAt and the slots after it amount to at now: the newest
// slot that is due, how many are, and how many of those lie more than grace
// back.
func (s *Schedule) Due(now time.Time, grace time.Duration, loc *time.Location) (slot time.Time, due, late int) {
	if s.NextAt == nil || s.NextAt.After(now) {
		return time.Time{}, 0, 0
	}
	slot = *s.NextAt
	if s.EverySeconds > 0 {
		every := time.Duration(s.EverySeconds) * time.Second
		due = int(now.Sub(slot)/every) + 1
		if old := now.Add(-grace).Sub(slot); old > 0 {
			late = int((old-1)/every) + 1
		}
		return slot.Add(time.Duration(due-1) * every), due, late
	}
	for at := slot; !at.After(now); {
		slot, due = at, due+1
		if now.Sub(at) > grace {
			late++
		}
		next, ok := s.Next(at, loc)
		if !ok || !next.After(at) {
			break
		}
		at = next
	}
	return slot, due, late
}

func parseTimeOfDay(v string) (h, m int, err error) {
	t, err := time.Parse("15:04", v)
	if err != nil || len(v) != 5 {
		return 0, 0, badSchedule("time %q: use HH:MM, for example 09:00", v)
	}
	return t.Hour(), t.Minute(), nil
}

var weekdays = map[string]time.Weekday{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

func parseWeekly(v string) (days [7]bool, clock string, err error) {
	names, clock, ok := strings.Cut(strings.TrimSpace(v), " ")
	if !ok {
		return days, "", badSchedule("weekly %q: use days and a time, for example \"mon,wed 09:00\"", v)
	}
	for _, n := range strings.Split(names, ",") {
		d, ok := weekdays[strings.ToLower(n)]
		if !ok {
			return days, "", badSchedule("weekday %q: use sun, mon, tue, wed, thu, fri or sat", n)
		}
		days[d] = true
	}
	clock = strings.TrimSpace(clock)
	_, _, err = parseTimeOfDay(clock)
	return days, clock, err
}

// ScheduleRequest is what a person asks for (POST /v1/schedules). Times are
// text: RFC 3339, or "2006-01-02 15:04" in the daemon machine's time.
type ScheduleRequest struct {
	_              [0]func()
	Name           string  `json:"name,omitempty"`
	Prompt         string  `json:"prompt"`
	At             string  `json:"at,omitempty"`
	EverySeconds   int64   `json:"every_seconds,omitempty"`
	Daily          string  `json:"daily,omitempty"`
	Weekly         string  `json:"weekly,omitempty"`
	SessionID      string  `json:"session_id,omitempty"`
	Reminder       string  `json:"-"` // only the daemon sets it
	ProjectDir     string  `json:"project_dir,omitempty"`
	Model          string  `json:"model,omitempty"`
	Effort         string  `json:"effort,omitempty"`
	PermissionMode string  `json:"permission_mode,omitempty"`
	Isolation      string  `json:"isolation,omitempty"`
	MaxTurns       int     `json:"max_turns,omitempty"`
	MaxRuntime     int     `json:"max_runtime,omitempty"`
	MaxBudget      float64 `json:"max_budget,omitempty"`
	// Expires is a time, a date, "never", or "" for the default: 30 days
	// for a repeating schedule.
	Expires string `json:"expires,omitempty"`

	// The limits of a reminder (Schedule), which the daemon sets.
	ModeCeiling        PermissionMode `json:"-"`
	SkillsGrantNothing bool           `json:"-"`
}

// ScheduleView is a schedule with the slots that come next.
type ScheduleView struct {
	*Schedule
	NextTimes []time.Time `json:"next_times,omitempty"`
}

// NewSchedule validates a request made at now and resolves it.
func NewSchedule(in ScheduleRequest, now time.Time, loc *time.Location) (*Schedule, error) {
	now = now.UTC()
	s := &Schedule{
		ID: NewID(PrefixSchedule), Name: strings.TrimSpace(in.Name), Prompt: in.Prompt,
		EverySeconds: in.EverySeconds, Daily: strings.TrimSpace(in.Daily), Weekly: strings.Join(strings.Fields(in.Weekly), " "),
		SessionID: strings.TrimSpace(in.SessionID), Reminder: in.Reminder, ModeCeiling: in.ModeCeiling, SkillsGrantNothing: in.SkillsGrantNothing, ProjectDir: strings.TrimSpace(in.ProjectDir),
		Model: strings.TrimSpace(in.Model), Effort: strings.ToLower(strings.TrimSpace(in.Effort)), Isolation: strings.ToLower(strings.TrimSpace(in.Isolation)),
		MaxTurns: in.MaxTurns, MaxRuntime: in.MaxRuntime, MaxBudget: in.MaxBudget,
		Status: ScheduleActive, Version: 1, Runs: []ScheduleRun{}, CreatedAt: now, UpdatedAt: now,
	}
	if strings.TrimSpace(s.Prompt) == "" {
		return nil, badSchedule("a prompt is required")
	}
	if len(s.Prompt) > MaxSchedulePrompt {
		return nil, badSchedule("the prompt is longer than %d bytes", MaxSchedulePrompt)
	}
	if s.Name == "" {
		s.Name = scheduleName(s.Prompt)
	}
	if len(s.Name) > maxScheduleName || strings.ContainsFunc(s.Name, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return nil, badSchedule("the name must be one line of at most %d bytes", maxScheduleName)
	}
	kinds := 0
	for _, set := range []bool{in.At != "", in.EverySeconds != 0, s.Daily != "", s.Weekly != ""} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		return nil, badSchedule("give exactly one of at, every, daily and weekly")
	}
	switch {
	case in.At != "":
		at, err := parseScheduleTime(in.At, loc)
		if err != nil {
			return nil, err
		}
		if !at.After(now) {
			return nil, badSchedule("at %s is in the past", in.At)
		}
		s.At = &at
	case in.EverySeconds != 0:
		if in.EverySeconds < int64(ScheduleMinEvery/time.Second) || in.EverySeconds > maxScheduleEverySecs {
			return nil, badSchedule("every must be at least 60 seconds and at most ten years")
		}
	case s.Daily != "":
		if _, _, err := parseTimeOfDay(s.Daily); err != nil {
			return nil, err
		}
	default:
		if _, _, err := parseWeekly(s.Weekly); err != nil {
			return nil, err
		}
	}
	if err := s.checkTarget(in.PermissionMode); err != nil {
		return nil, err
	}
	if in.MaxTurns < 0 || in.MaxRuntime < 0 || in.MaxBudget < 0 {
		return nil, badSchedule("limits must not be negative (0 is unlimited)")
	}
	switch exp := strings.TrimSpace(in.Expires); {
	case exp == "never" || (exp == "" && !s.Repeats()):
	case exp == "":
		at := now.Add(ScheduleDefaultLife)
		s.ExpiresAt = &at
	default:
		at, err := parseScheduleTime(exp, loc)
		if err != nil {
			return nil, err
		}
		if !at.After(now) {
			return nil, badSchedule("expires %s is in the past", exp)
		}
		s.ExpiresAt = &at
	}
	next, ok := s.NextSlot(now, loc)
	if !ok {
		return nil, badSchedule("it would expire before its first run")
	}
	s.NextAt = &next
	return s, nil
}

func (s *Schedule) checkTarget(mode string) error {
	if (s.SessionID == "") == (s.ProjectDir == "") {
		return badSchedule("give either a session or a project folder")
	}
	if s.SessionID != "" {
		if s.Model != "" || s.Effort != "" || mode != "" || s.Isolation != "" {
			return badSchedule("model, effort, permission_mode and isolation are for new sessions; an existing one keeps its own")
		}
		return nil
	}
	if !filepath.IsAbs(s.ProjectDir) {
		return badSchedule("project_dir %s must be an absolute path", s.ProjectDir)
	}
	s.ProjectDir = filepath.Clean(s.ProjectDir)
	if fi, err := os.Stat(s.ProjectDir); err != nil || !fi.IsDir() {
		return badSchedule("project_dir %s is not a folder", s.ProjectDir)
	}
	m, ok := ParsePermissionMode(mode)
	if !ok {
		return badSchedule("permission_mode %q: use auto, manual, acceptEdits, plan, dontAsk or bypassPermissions", mode)
	}
	s.PermissionMode = m
	switch s.Effort {
	case "", "low", "medium", "high", "xhigh", "max":
	default:
		return badSchedule("effort %q: use low, medium, high, xhigh or max", s.Effort)
	}
	if s.Isolation != "" && s.Isolation != "none" && s.Isolation != "worktree" {
		return badSchedule("isolation %q: use none or worktree", s.Isolation)
	}
	return nil
}

// NextSlot is Next, unless the schedule expires first.
func (s *Schedule) NextSlot(t time.Time, loc *time.Location) (time.Time, bool) {
	next, ok := s.Next(t, loc)
	if !ok || (s.ExpiresAt != nil && next.After(*s.ExpiresAt)) {
		return time.Time{}, false
	}
	return next, true
}

// View adds the next n slots from NextAt on.
func (s *Schedule) View(n int, loc *time.Location) *ScheduleView {
	v := &ScheduleView{Schedule: s}
	if s.NextAt == nil || s.Status != ScheduleActive {
		return v
	}
	for at, ok := *s.NextAt, true; ok && len(v.NextTimes) < n; at, ok = s.NextSlot(at, loc) {
		v.NextTimes = append(v.NextTimes, at)
		if !s.Repeats() {
			break
		}
	}
	return v
}

// LatePrompt is the prompt of a run that starts well after its slot.
func (s *Schedule) LatePrompt(slot, now time.Time, loc *time.Location) string {
	return fmt.Sprintf("This scheduled prompt was due %s and started %s.\n\n%s",
		slot.In(loc).Format(scheduleTimeLayout), now.In(loc).Format(scheduleTimeLayout), s.Prompt)
}

func parseScheduleTime(v string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC(), nil
	}
	for _, layout := range []string{scheduleTimeLayout, "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, v, loc); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, badSchedule("time %q: use \"2006-01-02 15:04\" or RFC 3339", v)
}

func scheduleName(prompt string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	r := []rune(strings.Join(strings.Fields(line), " "))
	if len(r) > 25 {
		r = append(r[:24], '…')
	}
	return strings.Map(func(c rune) rune {
		if c < ' ' || c == 0x7f {
			return -1
		}
		return c
	}, string(r))
}
