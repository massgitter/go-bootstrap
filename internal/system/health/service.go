// Package health backs the /live and /ready endpoints.
// /live answers "is the process alive" (always alive once up).
// /ready answers "can this service serve traffic" by running registered Checkers.
package health

import (
	"context"
	"sync"

	"go-bootstrap/internal/system/version"
)

type Checker interface {
	Name() string
	Check(ctx context.Context) error
}

type CheckerFunc struct {
	CheckerName string
	Run         func(ctx context.Context) error
}

func (c CheckerFunc) Name() string                    { return c.CheckerName }
func (c CheckerFunc) Check(ctx context.Context) error { return c.Run(ctx) }

type Service struct {
	serviceName string
	environment string
	build       version.Info

	mu       sync.RWMutex
	checkers []Checker
}

func NewService(serviceName, environment string, build version.Info) *Service {
	return &Service{serviceName: serviceName, environment: environment, build: build}
}

func (s *Service) Register(checker Checker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkers = append(s.checkers, checker)
}

type LivenessReport struct {
	Status  string       `json:"status"`
	Service string       `json:"service"`
	Build   version.Info `json:"build"`
}

func (s *Service) Liveness() LivenessReport {
	return LivenessReport{Status: "alive", Service: s.serviceName, Build: s.build}
}

type ReadinessCheckResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type ReadinessReport struct {
	Status  string                 `json:"status"`
	Service string                 `json:"service"`
	Checks  []ReadinessCheckResult `json:"checks"`
}

func (s *Service) Readiness(ctx context.Context) ReadinessReport {
	s.mu.RLock()
	checkers := make([]Checker, len(s.checkers))
	copy(checkers, s.checkers)
	s.mu.RUnlock()

	report := ReadinessReport{
		Status:  "ready",
		Service: s.serviceName,
		Checks:  make([]ReadinessCheckResult, 0, len(checkers)),
	}

	for _, checker := range checkers {
		result := ReadinessCheckResult{Name: checker.Name(), Status: "ok"}
		if err := checker.Check(ctx); err != nil {
			result.Status = "failing"
			result.Error = err.Error()
			report.Status = "not_ready"
		}
		report.Checks = append(report.Checks, result)
	}

	return report
}
