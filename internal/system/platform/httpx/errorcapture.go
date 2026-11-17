package httpx

import "context"

type ErrorDetail struct {
	Code    string
	Message string
}

func WithErrorDetail(ctx context.Context) (context.Context, *ErrorDetail) {
	detail := &ErrorDetail{}
	return context.WithValue(ctx, errorContextKey, detail), detail
}

func ErrorDetailFromContext(ctx context.Context) *ErrorDetail {
	val := ctx.Value(errorContextKey)
	if val == nil {
		return nil
	}
	detail, _ := val.(*ErrorDetail)
	return detail
}
