package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/golang-jwt/jwt/v5"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Operation bits match Core-API's admin permissions; scope keys remain configuration.
const (
	Read   uint64 = 1
	Create uint64 = 2
	Update uint64 = 4
	Delete uint64 = 8
)

// Claims matches Core-API access tokens: scope masks live under data.scopes.
type Claims struct {
	jwt.RegisteredClaims
	Type string `json:"type"`
	Data struct {
		Scopes map[string]uint64 `json:"scopes"`
	} `json:"data"`
}

// Require verifies the shared JWT locally; it does not query Core-API accounts.
func Require(key []byte, scope string, permission uint64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			parts := strings.Fields(r.Header.Get("Authorization"))
			if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpresponse.Error(w, http.StatusUnauthorized, httpresponse.MissingToken, "Authentication required")
				return
			}
			claims := &Claims{}
			_, err := jwt.ParseWithClaims(parts[1], claims, func(*jwt.Token) (any, error) { return key, nil },
				jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience("admin"),
				jwt.WithExpirationRequired(), jwt.WithIssuedAt())
			id, idErr := strconv.ParseUint(claims.Subject, 10, 64)
			if err != nil || claims.Type != "access" || idErr != nil || id == 0 || claims.ID == "" ||
				claims.IssuedAt == nil || claims.ExpiresAt == nil || !claims.ExpiresAt.After(claims.IssuedAt.Time) {
				w.Header().Set("WWW-Authenticate", "Bearer")
				code := httpresponse.InvalidToken
				if errors.Is(err, jwt.ErrTokenExpired) {
					code = httpresponse.TokenExpired
				}
				httpresponse.Error(w, http.StatusUnauthorized, code, "Invalid authentication token")
				return
			}
			if claims.Data.Scopes[scope]&permission != permission {
				httpresponse.Error(w, http.StatusForbidden, httpresponse.PermissionRequired, "Permission denied")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), claimsKey{}, claims)))
		})
	}
}

// ClaimsFromContext returns claims already verified by Require.
func ClaimsFromContext(ctx context.Context) (*Claims, bool) {
	claims, ok := ctx.Value(claimsKey{}).(*Claims)
	return claims, ok
}

type claimsKey struct{}
