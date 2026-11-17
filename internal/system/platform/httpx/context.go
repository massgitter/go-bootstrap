package httpx

import "context"

type contextKey string

const (
	actorContextKey           contextKey = "actor"
	requestIDContextKey       contextKey = "request_id"
	errorContextKey           contextKey = "error_detail"
	clientPublicKeyContextKey contextKey = "client_public_key"
)

func WithClientPublicKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, clientPublicKeyContextKey, key)
}

func ClientPublicKeyFromContext(ctx context.Context) string {
	val := ctx.Value(clientPublicKeyContextKey)
	if val == nil {
		return ""
	}
	s, _ := val.(string)
	return s
}

type Actor struct {
	ID   string `json:"id"`
	Role string `json:"role"`
}

func WithActor(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorContextKey, actor)
}

func ActorFromContext(ctx context.Context) (Actor, bool) {
	val := ctx.Value(actorContextKey)
	if val == nil {
		return Actor{}, false
	}
	actor, ok := val.(Actor)
	return actor, ok
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey, requestID)
}

func RequestIDFromContext(ctx context.Context) string {
	val := ctx.Value(requestIDContextKey)
	if val == nil {
		return ""
	}
	s, _ := val.(string)
	return s
}
