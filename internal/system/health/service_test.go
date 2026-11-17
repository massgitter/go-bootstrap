package health

import (
	"context"
	"errors"
	"testing"

	"go-bootstrap/internal/system/version"
)

func TestHealthService(t *testing.T) {
	svc := NewService("test-svc", "testing", version.Current())

	live := svc.Liveness()
	if live.Status != "alive" {
		t.Fatalf("expected live status 'alive', got %q", live.Status)
	}

	ready := svc.Readiness(context.Background())
	if ready.Status != "ready" {
		t.Fatalf("expected ready status 'ready', got %q", ready.Status)
	}

	svc.Register(CheckerFunc{
		CheckerName: "failing-db",
		Run: func(ctx context.Context) error {
			return errors.New("db disconnected")
		},
	})

	readyAfterFail := svc.Readiness(context.Background())
	if readyAfterFail.Status != "not_ready" {
		t.Fatalf("expected status 'not_ready', got %q", readyAfterFail.Status)
	}
	if len(readyAfterFail.Checks) != 1 || readyAfterFail.Checks[0].Status != "failing" {
		t.Fatalf("expected 1 failing check, got %+v", readyAfterFail.Checks)
	}
}
