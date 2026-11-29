package jobs

import (
	"errors"

	"github.com/hibiken/asynq"
	"github.com/hibiken/asynqmon"
)

// OpenMonitor uses the SDK's own read-only queue, task, worker and scheduler views.
// The application protects the entire mount with Core's system READ permission.
func OpenMonitor(redisURL string) (*asynqmon.HTTPHandler, error) {
	connection, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		return nil, errors.New("invalid jobs redis connection settings")
	}
	return asynqmon.New(asynqmon.Options{
		RootPath: "/admin/jobs", RedisConnOpt: connection, ReadOnly: true,
	}), nil
}
