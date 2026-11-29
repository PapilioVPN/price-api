// Package sockets serves public and authenticated live asset-price updates.
package sockets

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	wsserver "github.com/PapilioVPN/go-bridge/streams/ws/server"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/semaphore"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices/representation"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Handler struct {
	client          *redis.Client
	config          settings.WebSocketConfig
	public, private *wsserver.Handler
	capacity        *semaphore.Weighted
}

func New(client *redis.Client, cfg settings.WebSocketConfig) (*Handler, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	h := &Handler{client: client, config: cfg, capacity: semaphore.NewWeighted(cfg.MaxConnections)}
	options := wsserver.Config{MaxMessageBytes: cfg.MaxMessageBytes, Options: websocket.AcceptOptions{
		OriginPatterns: cfg.OriginPatterns, Subprotocols: []string{"prices.v1"},
	}}
	var err error
	h.public, err = wsserver.New(options, h.publicSession)
	if err != nil {
		return nil, err
	}
	h.private, err = wsserver.New(options, h.privateSession)
	if err != nil {
		return nil, err
	}
	return h, nil
}

func (h *Handler) RegisterRoutes(router chi.Router, key []byte, scope string) {
	router.Method(http.MethodGet, "/assets/prices/ws", h.limit(h.public))
	router.Method(http.MethodGet, "/admin/assets/prices/ws",
		browserToken(auth.Require(key, scope, auth.Read)(h.limit(h.private))))
}

func (h *Handler) Close(ctx context.Context) error {
	return errors.Join(h.public.Close(ctx), h.private.Close(ctx))
}

func (h *Handler) limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !h.capacity.TryAcquire(1) {
			httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.ServerError, "WebSocket capacity reached")
			return
		}
		defer h.capacity.Release(1)
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) publicSession(ctx context.Context, _ *http.Request, conn *websocket.Conn) error {
	return stream(ctx, h, conn, h.config.Channel+":public")
}

func (h *Handler) privateSession(ctx context.Context, _ *http.Request, conn *websocket.Conn) error {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		return errors.New("missing verified WebSocket identity")
	}
	ctx, cancel := context.WithDeadline(ctx, claims.ExpiresAt.Time)
	defer cancel()
	return stream(ctx, h, conn, h.config.Channel+":private")
}

// Redis owns reconnect and bounded subscription buffering; Bridge owns socket
// admission/cleanup. No local broadcast hub or per-update database read is used.
func stream(ctx context.Context, h *Handler, conn *websocket.Conn, channel string) error {
	ctx = conn.CloseRead(ctx)
	sub := h.client.Subscribe(ctx, channel)
	defer sub.Close()
	if _, err := sub.ReceiveTimeout(ctx, h.config.WriteTimeout); err != nil {
		return err
	}
	messages := sub.Channel(redis.WithChannelSendTimeout(h.config.WriteTimeout))
	for {
		select {
		case <-ctx.Done():
			return nil
		case message, ok := <-messages:
			if !ok {
				return nil
			}
			writeCtx, cancel := context.WithTimeout(ctx, h.config.WriteTimeout)
			err := conn.Write(writeCtx, websocket.MessageText, []byte(message.Payload))
			cancel()
			if err != nil {
				return err
			}
		}
	}
}

// Browsers cannot set Authorization in WebSocket(). A separate offered protocol
// carries the JWT; the server negotiates only prices.v1 and never echoes it.
func browserToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			for _, value := range strings.Split(strings.Join(r.Header.Values("Sec-WebSocket-Protocol"), ","), ",") {
				if token, ok := strings.CutPrefix(strings.TrimSpace(value), "bearer."); ok {
					r.Header.Set("Authorization", "Bearer "+token)
					break
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// EncodePrivate builds the existing private wire shape once per price update,
// before Redis fan-out, rather than once per connected client.
func EncodePrivate(value domain.Result) ([]byte, error) {
	return json.Marshal(representation.ResultOf(value))
}
