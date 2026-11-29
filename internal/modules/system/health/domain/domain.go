// Package domain defines dependency health measurements and clock records.
package domain

import "time"

type ServerTime struct {
	Time     time.Time `json:"server_time"`
	Timezone string    `json:"server_timezone"`
}

type Measurement[T any] struct {
	Status     string  `json:"status"`
	Value      T       `json:"value"`
	DurationMS float64 `json:"duration_ms"`
}

type PublicTime struct {
	Time     time.Time `json:"datetime"`
	Timezone string    `json:"timezone"`
}

type Public struct {
	Status     string      `json:"status"`
	ServerTime *PublicTime `json:"server_time"`
	DurationMS float64     `json:"duration_ms"`
}
