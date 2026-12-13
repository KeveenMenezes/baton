package store

import (
	"context"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Store is the persistence port. Implementations must make every write atomic and serialized per task (one lock),
// and must never lose a Log entry.
type Store interface {
	Task(ctx context.Context, id string) (model.Task, error)
	Tasks(ctx context.Context, epic string) ([]model.Task, error)
	State(ctx context.Context, id string) (model.State, error)
	// UpdateState runs fn on the current state under the task's lock and saves what it returns.
	UpdateState(ctx context.Context, id string, fn func(model.State) (model.State, error)) error
	Log(ctx context.Context, id, text string) error
}
