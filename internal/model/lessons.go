package model

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// What a provider's refusal taught about one of its models: that it writes at
// most so much, takes no pictures, no effort level, no temperature or no output
// limit, or is asked with another API. It saves the refused request each time.
// But a refusal is only words, which can be read wrongly, and a server is set up
// anew: a lesson ends after LessonTime, and the next request asks again. The
// person is told of each one.

// LessonTime is how long a lesson counts.
const LessonTime = time.Hour

// toldTime is how long a person is not told the same again.
const toldTime = 24 * time.Hour

// The kinds of lessons, as the event model.learned names them.
const (
	LessonOutput      = "output_limit"
	LessonCredit      = "credit_limit" // of the account, for this request only
	LessonImages      = "no_images"
	LessonNoLimit     = "no_output_limit" // no field for one, by either name
	LessonTemperature = "no_temperature"
	LessonEffort      = "no_effort" // told by model.effort_off
	LessonAPI         = "other_api"
)

// Lesson is what a person is told.
type Lesson struct {
	Kind, Provider, Model string
	Limit                 int       // tokens, of the two limits
	API                   Wire      // of LessonAPI
	Until                 time.Time // zero: it is not kept
}

// lessonClock is the time; tests set it.
var lessonClock = time.Now

// Lessons are the lessons of one kind, by provider and model. The zero value
// is ready.
type Lessons[T any] struct {
	mu   sync.Mutex
	kept map[string]lesson[T]
}

type lesson[T any] struct {
	value T
	until time.Time
	says  *Lesson
}

// Learn keeps value for LessonTime and tells the person of it, now or with
// the next request that ctx can tell of. says is nil when something else does.
func (l *Lessons[T]) Learn(ctx context.Context, key string, value T, says *Lesson) {
	until := lessonClock().Add(LessonTime)
	if says != nil {
		says.Until = until
		slog.Info("a refusal says something about a model", "kind", says.Kind, "provider", says.Provider, "model", says.Model, "limit", says.Limit, "until", until.Format(time.RFC3339))
	}
	l.mu.Lock()
	if l.kept == nil {
		l.kept = map[string]lesson[T]{}
	}
	l.kept[key] = lesson[T]{value, until, says}
	l.mu.Unlock()
	Tell(ctx, says)
}

// Of is the lesson for key, while it counts.
func (l *Lessons[T]) Of(ctx context.Context, key string) (value T, ok bool) {
	l.mu.Lock()
	k, ok := l.kept[key]
	if ok && !lessonClock().Before(k.until) {
		delete(l.kept, key)
		l.mu.Unlock()
		return value, false
	}
	l.mu.Unlock()
	if ok {
		Tell(ctx, k.says)
	}
	return k.value, ok
}

// keys are those that begin with prefix, without it, in order.
func (l *Lessons[T]) keys(prefix string) (names []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, k := range l.kept {
		if name, ok := strings.CutPrefix(key, prefix); ok && lessonClock().Before(k.until) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

type lessonTellerKey struct{}

// WithLessonTeller returns a context whose model requests report to fn what
// was learned about their model, each thing once a day.
func WithLessonTeller(ctx context.Context, fn func(Lesson)) context.Context {
	return context.WithValue(ctx, lessonTellerKey{}, fn)
}

var told struct {
	sync.Mutex
	at map[Lesson]time.Time
}

// Tell reports l where ctx has somebody to tell, once a day.
func Tell(ctx context.Context, l *Lesson) {
	fn, _ := ctx.Value(lessonTellerKey{}).(func(Lesson))
	if l == nil || fn == nil {
		return
	}
	key, now := *l, lessonClock()
	key.Until = time.Time{}
	if l.Kind == LessonCredit {
		key.Limit = 0 // it changes with each request
	}
	told.Lock()
	at, before := told.at[key]
	if again := !before || now.Sub(at) >= toldTime; !again {
		told.Unlock()
		return
	}
	if told.at == nil {
		told.at = map[Lesson]time.Time{}
	}
	told.at[key] = now
	told.Unlock()
	fn(*l)
}
