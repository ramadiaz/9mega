package integrations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/web"

	"app/models"
)

var failureLimit = rate.Per(20, 15*time.Minute)

const (
	tokenPrefix   = "9mt_"
	tokenBytes    = 32
	touchInterval = time.Minute
)

type contextKey struct{}

func ClientFrom(ctx context.Context) (models.IntegrationClient, bool) {
	client, ok := ctx.Value(contextKey{}).(models.IntegrationClient)

	return client, ok
}

func hashOf(token string) string {
	sum := sha256.Sum256([]byte(token))

	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}

	return tokenPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

type Bearer struct{}

func (Bearer) Handle(r *web.Request, next web.Next) *web.Response {
	key := "integration-auth:" + r.IP()

	token := r.BearerToken()
	if !strings.HasPrefix(token, tokenPrefix) {
		return denied(r, key)
	}

	client, err := model.Query[models.IntegrationClient]().
		WhereEq("token_hash", hashOf(token)).
		WhereNull("revoked_at").
		First(r)
	if errors.Is(err, sql.ErrNoRows) {
		return denied(r, key)
	}

	if err != nil {
		return web.Fail(err)
	}

	if client.LastUsedAt == nil || time.Since(*client.LastUsedAt) > touchInterval {
		_, _ = model.Query[models.IntegrationClient]().
			WhereEq("id", client.ID).
			Update(r, db.Values{"last_used_at": time.Now()})
	}

	return next(r.WithContext(context.WithValue(r.Context(), contextKey{}, client)))
}

func newID() string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)

	return hex.EncodeToString(raw)
}

func throttled(r *web.Request, key string) *web.Response {
	_, err := rate.Check(r, key, failureLimit)
	if err == nil {
		return nil
	}

	tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
	if !ok {
		return web.Fail(err)
	}

	seconds := max(int(math.Ceil(tooMany.RetryAfter.Seconds())), 1)

	return web.Abortf(http.StatusTooManyRequests, "Too many invalid tokens, try again in %d seconds", seconds).
		WithHeader("Retry-After", fmt.Sprint(seconds))
}

func denied(r *web.Request, key string) *web.Response {
	if blocked := throttled(r, key); blocked != nil {
		return blocked
	}

	if err := rate.Hit(r, key, failureLimit); err != nil {
		return web.Fail(err)
	}

	return web.Abortf(http.StatusUnauthorized, "Integration token is missing or invalid")
}
