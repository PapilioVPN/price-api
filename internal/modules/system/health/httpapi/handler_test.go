package httpapi_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/system/health/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/system/health/domain"
	"github.com/PapilioVPN/price-api/internal/modules/system/health/httpapi"
)

type pgProbe struct {
	available bool
	err       error
}

func (p pgProbe) Ping(context.Context) (bool, error) { return p.available, p.err }
func (p pgProbe) Time(context.Context) (*domain.ServerTime, error) {
	if !p.available {
		return nil, p.err
	}
	return &domain.ServerTime{Time: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), Timezone: "UTC"}, p.err
}

type redisProbe bool

func (p redisProbe) Ping(context.Context) (bool, error) { return bool(p), nil }

func TestPublicHealthKnownOutageAndUnexpectedFailure(t *testing.T) {
	for _, test := range []struct {
		name  string
		pg    pgProbe
		redis redisProbe
		code  int
		body  string
	}{
		{"healthy", pgProbe{available: true}, true, 200, `"status":"ok"`},
		{"postgres down", pgProbe{}, true, 200, `"server_time":null`},
		{"redis down", pgProbe{available: true}, false, 200, `"status":"nok"`},
		{"unexpected", pgProbe{err: errors.New("private database error")}, true, 500, `"message":"Internal server error"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := httpapi.Handler{Service: services.Service{Postgres: test.pg, Redis: test.redis}, Timeout: time.Second}
			response := httptest.NewRecorder()
			h.Public(response, httptest.NewRequest("GET", "/health", nil))
			if response.Code != test.code || !strings.Contains(response.Body.String(), test.body) || strings.Contains(response.Body.String(), "private") {
				t.Fatalf("response = %d %s", response.Code, response.Body.String())
			}
		})
	}
}
