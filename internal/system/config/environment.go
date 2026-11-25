package config

import (
	"fmt"
	"strings"
)

type Environment string

const (
	EnvironmentDevelopment Environment = "development"
	EnvironmentStaging     Environment = "staging"
	EnvironmentProduction  Environment = "production"
	EnvironmentTesting     Environment = "testing"
)

func ParseEnvironment(value string) (Environment, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "development", "dev":
		return EnvironmentDevelopment, nil
	case "staging", "stage", "qa", "uat":
		return EnvironmentStaging, nil
	case "production", "prod":
		return EnvironmentProduction, nil
	case "testing", "test":
		return EnvironmentTesting, nil
	default:
		return "", fmt.Errorf("unsupported environment: %q (expected development, staging, production, or testing)", value)
	}
}

func (e Environment) String() string {
	return string(e)
}

func (e Environment) IsProduction() bool {
	return e == EnvironmentProduction
}

func (e Environment) IsDevelopment() bool {
	return e == EnvironmentDevelopment
}
