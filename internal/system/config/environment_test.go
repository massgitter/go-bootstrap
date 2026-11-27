package config

import (
	"testing"
)

func TestParseEnvironment(t *testing.T) {
	tests := []struct {
		input       string
		expected    Environment
		expectError bool
	}{
		{"development", EnvironmentDevelopment, false},
		{"dev", EnvironmentDevelopment, false},
		{"DEV", EnvironmentDevelopment, false},
		{"qa", EnvironmentQA, false},
		{"QA", EnvironmentQA, false},
		{"uat", EnvironmentUAT, false},
		{"UAT", EnvironmentUAT, false},
		{"staging", EnvironmentStaging, false},
		{"stage", EnvironmentStaging, false},
		{"production", EnvironmentProduction, false},
		{"prod", EnvironmentProduction, false},
		{"testing", EnvironmentTesting, false},
		{"test", EnvironmentTesting, false},
		{"invalid", "", true},
		{"", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseEnvironment(tt.input)
			if (err != nil) != tt.expectError {
				t.Fatalf("ParseEnvironment(%q) error = %v, expectError = %v", tt.input, err, tt.expectError)
			}
			if got != tt.expected {
				t.Errorf("ParseEnvironment(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestEnvironmentMethods(t *testing.T) {
	if !EnvironmentQA.IsQA() {
		t.Errorf("expected EnvironmentQA.IsQA() to be true")
	}
	if EnvironmentQA.IsStaging() {
		t.Errorf("expected EnvironmentQA.IsStaging() to be false")
	}
	if EnvironmentQA.String() != "qa" {
		t.Errorf("expected EnvironmentQA.String() == 'qa', got %q", EnvironmentQA.String())
	}

	if !EnvironmentUAT.IsUAT() {
		t.Errorf("expected EnvironmentUAT.IsUAT() to be true")
	}
	if EnvironmentUAT.IsStaging() {
		t.Errorf("expected EnvironmentUAT.IsStaging() to be false")
	}
	if EnvironmentUAT.String() != "uat" {
		t.Errorf("expected EnvironmentUAT.String() == 'uat', got %q", EnvironmentUAT.String())
	}

	if !EnvironmentStaging.IsStaging() {
		t.Errorf("expected EnvironmentStaging.IsStaging() to be true")
	}
	if !EnvironmentProduction.IsProduction() {
		t.Errorf("expected EnvironmentProduction.IsProduction() to be true")
	}
	if !EnvironmentDevelopment.IsDevelopment() {
		t.Errorf("expected EnvironmentDevelopment.IsDevelopment() to be true")
	}
	if !EnvironmentTesting.IsTesting() {
		t.Errorf("expected EnvironmentTesting.IsTesting() to be true")
	}
	if !EnvironmentDevelopment.IsDev() {
		t.Errorf("expected EnvironmentDevelopment.IsDev() to be true")
	}
	if EnvironmentQA.IsDev() {
		t.Errorf("expected EnvironmentQA.IsDev() to be false")
	}
}
