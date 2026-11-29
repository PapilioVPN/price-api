// Package services executes dependency health probes and assembles measurements.
package services

import (
	"context"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/system/health/domain"
)

type PostgresProbe interface {
	Ping(context.Context) (bool, error)
	Time(context.Context) (*domain.ServerTime, error)
}

type RedisProbe interface {
	Ping(context.Context) (bool, error)
}

type Service struct {
	Postgres PostgresProbe
	Redis    RedisProbe
}

func (s Service) CheckPostgres(ctx context.Context) (domain.Measurement[bool], error) {
	return measure(ctx, s.Postgres.Ping, func(value bool) bool { return value })
}

func (s Service) CheckRedis(ctx context.Context) (domain.Measurement[bool], error) {
	return measure(ctx, s.Redis.Ping, func(value bool) bool { return value })
}

func (s Service) ReadTime(ctx context.Context) (domain.Measurement[*domain.ServerTime], error) {
	return measure(ctx, s.Postgres.Time, func(value *domain.ServerTime) bool { return value != nil })
}

func (s Service) Check(ctx context.Context) (domain.Public, error) {
	started := time.Now()
	clock, err := s.ReadTime(ctx)
	if err != nil {
		return domain.Public{}, err
	}
	redis, err := s.CheckRedis(ctx)
	if err != nil {
		return domain.Public{}, err
	}
	result := domain.Public{Status: "nok", DurationMS: float64(time.Since(started)) / float64(time.Millisecond)}
	if clock.Value != nil {
		result.ServerTime = &domain.PublicTime{Time: clock.Value.Time, Timezone: clock.Value.Timezone}
	}
	if clock.Status == "ok" && redis.Status == "ok" {
		result.Status = "ok"
	}
	return result, nil
}

func measure[T any](ctx context.Context, probe func(context.Context) (T, error), available func(T) bool) (domain.Measurement[T], error) {
	started := time.Now()
	value, err := probe(ctx)
	result := domain.Measurement[T]{Status: "nok", Value: value, DurationMS: float64(time.Since(started)) / float64(time.Millisecond)}
	if err == nil && available(value) {
		result.Status = "ok"
	}
	return result, err
}
