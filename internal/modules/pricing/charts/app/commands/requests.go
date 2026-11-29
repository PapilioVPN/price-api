package commands

import "context"

type Queue interface {
	Enqueue(context.Context) (string, error)
	EnqueueCompaction(context.Context) (string, error)
}

// Requests submits manual persistence without reading prices or configuration.
type Requests struct{ Queue Queue }

func (c Requests) Create(ctx context.Context) (string, error) { return c.Queue.Enqueue(ctx) }

func (c Requests) Compact(ctx context.Context) (string, error) { return c.Queue.EnqueueCompaction(ctx) }
