package model

import (
	"context"
	"testing"
	"time"
)

// What a refusal taught is told once, also when nobody could be told at first,
// and it ends.
func TestLessonsEnd(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	lessonClock = func() time.Time { return now }
	defer func() { lessonClock = time.Now }()
	var heard []Lesson
	ctx := WithLessonTeller(context.Background(), func(l Lesson) { heard = append(heard, l) })
	var l Lessons[int]
	l.Learn(context.Background(), "a/m", 64000, &Lesson{Kind: LessonOutput, Provider: "lessons-test", Model: "m", Limit: 64000})
	if n, ok := l.Of(context.Background(), "a/m"); !ok || n != 64000 || len(heard) != 0 {
		t.Fatalf("%d %v, told %v", n, ok, heard)
	}
	l.Of(ctx, "a/m")
	l.Of(ctx, "a/m")
	if len(heard) != 1 || heard[0].Limit != 64000 || !heard[0].Until.Equal(now.Add(LessonTime)) {
		t.Fatalf("told %+v", heard)
	}
	if k := l.keys("a/"); len(k) != 1 || k[0] != "m" {
		t.Errorf("%q", k)
	}
	now = now.Add(LessonTime)
	if _, ok := l.Of(ctx, "a/m"); ok || len(l.keys("")) != 0 {
		t.Error("it still counts")
	}
	l.Learn(ctx, "a/m", 64000, &Lesson{Kind: LessonOutput, Provider: "lessons-test", Model: "m", Limit: 64000})
	if len(heard) != 1 {
		t.Error("the same again within a day")
	}
	l.Learn(ctx, "a/m", 32000, &Lesson{Kind: LessonOutput, Provider: "lessons-test", Model: "m", Limit: 32000})
	now = now.Add(25 * time.Hour)
	l.Learn(ctx, "a/m", 32000, &Lesson{Kind: LessonOutput, Provider: "lessons-test", Model: "m", Limit: 32000})
	if len(heard) != 3 {
		t.Errorf("told %d times, want 3", len(heard))
	}
}
