package domain_test

import (
	"testing"

	"water-pipeline-isolation-verification/domain"
)

func TestCompleteStageChain(t *testing.T) {
	chain := []domain.WorkStage{
		domain.StagePlanned, domain.StageIsolating, domain.StageIsolated,
		domain.StageRestoreReady, domain.StageRestoring, domain.StageAccepted,
	}
	for index := 0; index < len(chain)-1; index++ {
		if err := domain.RequireTransition(chain[index], chain[index+1]); err != nil {
			t.Fatalf("transition %s -> %s: %v", chain[index], chain[index+1], err)
		}
	}
}

func TestStageRejectsSkippedAndTerminalTransitions(t *testing.T) {
	tests := []struct {
		name string
		from domain.WorkStage
		to   domain.WorkStage
	}{
		{"planned skip", domain.StagePlanned, domain.StageIsolated},
		{"reverse", domain.StageRestoreReady, domain.StageIsolated},
		{"terminal", domain.StageAccepted, domain.StagePlanned},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := domain.RequireTransition(test.from, test.to); err == nil {
				t.Fatal("expected transition to be rejected")
			}
		})
	}
}

func TestIsolationMeasurementChoosesDocumentedStage(t *testing.T) {
	tests := []struct {
		name    string
		current domain.WorkStage
		value   domain.PressureKPa
		want    domain.WorkStage
	}{
		{"excess requires retest", domain.StageIsolated, 51, domain.StageRetestRequired},
		{"qualified becomes ready", domain.StageIsolated, 50, domain.StageRestoreReady},
		{"qualified retest becomes ready", domain.StageRetestRequired, 49, domain.StageRestoreReady},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := domain.IsolationMeasurementStage(test.current, test.value, 50)
			if err != nil || got != test.want {
				t.Fatalf("got stage %s, err %v; want %s", got, err, test.want)
			}
		})
	}
}
