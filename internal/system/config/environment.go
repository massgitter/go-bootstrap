package config

import (
	"fmt"
	"strings"
)

type Environment string

const (
	EnvironmentDevelopment Environment = "development"
	EnvironmentQA          Environment = "qa"
	EnvironmentUAT         Environment = "uat"
	EnvironmentStaging     Environment = "staging"
	EnvironmentProduction  Environment = "production"
	EnvironmentTesting     Environment = "testing"
)

func ParseEnvironment(value string) (Environment, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "development", "dev":
		return EnvironmentDevelopment, nil
	case "qa":
		return EnvironmentQA, nil
	case "uat":
		return EnvironmentUAT, nil
	case "staging", "stage":
		return EnvironmentStaging, nil
	case "production", "prod":
		return EnvironmentProduction, nil
	case "testing", "test":
		return EnvironmentTesting, nil
	default:
		return "", fmt.Errorf("unsupported environment: %q (expected development, qa, uat, staging, production, or testing)", value)
	}
}

func (e Environment) String() string {
	return string(e)
}

func (e Environment) IsProduction() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentProduction) || val == "prod"
}

func (e Environment) IsStaging() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentStaging) || val == "stage"
}

func (e Environment) IsDevelopment() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentDevelopment) || val == "dev"
}

func (e Environment) IsQA() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentQA)
}

func (e Environment) IsUAT() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentUAT)
}

func (e Environment) IsTesting() bool {
	val := strings.ToLower(strings.TrimSpace(string(e)))
	return val == string(EnvironmentTesting) || val == "test" || val == "fake"
}

func (e Environment) IsDev() bool {
	return e.IsDevelopment() || e.IsTesting()
}
