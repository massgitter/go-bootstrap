package version

import (
	"runtime"
	"time"
)

var (
	ServiceName = "go-bootstrap"
	GitCommit   = "dev"
	BuildDate   = time.Now().UTC().Format(time.RFC3339)
	Version     = "1.0.0-dev"
)

type Info struct {
	ServiceName string `json:"serviceName,omitempty"`
	Version     string `json:"version"`
	GitCommit   string `json:"gitCommit"`
	BuildDate   string `json:"buildDate"`
	GoVersion   string `json:"goVersion"`
	Platform    string `json:"platform"`
}

func Current() Info {
	return Info{
		ServiceName: ServiceName,
		Version:     Version,
		GitCommit:   GitCommit,
		BuildDate:   BuildDate,
		GoVersion:   runtime.Version(),
		Platform:    runtime.GOOS + "/" + runtime.GOARCH,
	}
}
