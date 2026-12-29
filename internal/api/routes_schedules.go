package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
)

// Schedules is the backend of the schedule routes (PRD-063).
type Schedules interface {
	// Create resolves and stores a schedule; with dryRun it stores nothing.
	Create(ctx context.Context, in core.ScheduleRequest, dryRun bool) (*core.ScheduleView, error)
	List(ctx context.Context) ([]*core.ScheduleView, error)
	Get(ctx context.Context, id string) (*core.ScheduleView, error)
	Delete(ctx context.Context, id string) error
	Pause(ctx context.Context, id string) (*core.ScheduleView, error)
	Resume(ctx context.Context, id string) (*core.ScheduleView, error)
	RunNow(ctx context.Context, id string) (*core.ScheduleView, error)
	// Active counts this machine's active schedules; next is the earliest
	// slot.
	Active(ctx context.Context) (n int, next time.Time)
}

// SetSchedules installs the schedule routes' backend.
func (s *Server) SetSchedules(b Schedules) { s.schedules = b }

func (s *Server) mountScheduleRoutes(r chi.Router) {
	with := func(status int, fn func(w http.ResponseWriter, r *http.Request) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if s.schedules == nil {
				respondError(w, r, NewError(http.StatusNotFound, "schedules_unavailable", "schedules run on the per-user daemon only"))
				return
			}
			out, err := fn(w, r)
			if errors.Is(err, core.ErrInvalidSchedule) {
				err = errUnprocessable(err.Error())
			}
			if err != nil {
				respondError(w, r, err)
				return
			}
			if out == nil {
				w.WriteHeader(status)
				return
			}
			writeJSON(w, status, out)
		}
	}
	r.Get("/schedules", with(http.StatusOK, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		all, err := s.schedules.List(r.Context())
		return map[string]any{"schedules": all}, err
	}))
	// ?dry_run=true answers what would be stored, for a confirmation.
	r.Post("/schedules", with(http.StatusCreated, func(w http.ResponseWriter, r *http.Request) (any, error) {
		dry, err := queryBool(r, "dry_run", false)
		if err != nil {
			return nil, err
		}
		var in core.ScheduleRequest
		if err := decodeJSON(w, r, &in); err != nil {
			return nil, err
		}
		if !dry && s.fromProgram(r) { // it asks to confirm, and runs when nobody looks
			return nil, NewError(http.StatusForbidden, "only_the_person", onlyThePerson)
		}
		return s.schedules.Create(r.Context(), in, dry)
	}))
	r.Get("/schedules/{schedule_id}", with(http.StatusOK, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return s.schedules.Get(r.Context(), pathID(r, "schedule_id"))
	}))
	r.Delete("/schedules/{schedule_id}", with(http.StatusNoContent, func(_ http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.schedules.Delete(r.Context(), pathID(r, "schedule_id"))
	}))
	for op, fn := range map[string]func(context.Context, string) (*core.ScheduleView, error){
		"pause":  func(ctx context.Context, id string) (*core.ScheduleView, error) { return s.schedules.Pause(ctx, id) },
		"resume": func(ctx context.Context, id string) (*core.ScheduleView, error) { return s.schedules.Resume(ctx, id) },
		"run":    func(ctx context.Context, id string) (*core.ScheduleView, error) { return s.schedules.RunNow(ctx, id) },
	} {
		r.Post("/schedules/{schedule_id}/"+op, with(http.StatusOK, func(_ http.ResponseWriter, r *http.Request) (any, error) {
			if op != "pause" && s.fromProgram(r) {
				return nil, NewError(http.StatusForbidden, "only_the_person", onlyThePerson)
			}
			return fn(r.Context(), pathID(r, "schedule_id"))
		}))
	}
}
