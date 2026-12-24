package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kuberight/kuberight/internal/forecast"
)

func TestHorizonAndHistoryPlan(t *testing.T) {
	var requests, results bytes.Buffer
	inputs := json.NewEncoder(&requests)
	train := 864
	if err := inputs.Encode(input{Plan: &train, Horizon: 288}); err != nil {
		t.Fatal(err)
	}
	values := make([]float64, train)
	for i := range values {
		values[i] = float64(i%24)/100 + .1
	}
	if err := inputs.Encode(input{Samples: values, Resource: "cpu", Step: 300, Horizon: 288}); err != nil {
		t.Fatal(err)
	}
	if err := run(&requests, &results); err != nil {
		t.Fatal(err)
	}
	answers := json.NewDecoder(&results)
	var plan forecast.HistoryPlan
	if err := answers.Decode(&plan); err != nil {
		t.Fatal(err)
	}
	if plan.SelectionFolds != 1 || plan.EvaluationFolds != 1 || plan.CalibrationFolds != 0 ||
		plan.MinimumSelectionSamples != train || plan.MinimumCalibrationSamples != 2304 {
		t.Fatalf("unexpected 24h fold budget %+v", plan)
	}
	var actual forecast.Response
	if err := answers.Decode(&actual); err != nil {
		t.Fatal(err)
	}
	if len(actual.Predictions) != 288 || len(actual.ConfidenceIntervals) != 288 ||
		actual.ModelVersion != forecast.EngineVersion || actual.Calibration == nil || actual.Calibration.Calibrated {
		t.Fatalf("incorrect coverage or horizon, model %s", actual.Model)
	}
}

func TestInvalidInputFailsClosed(t *testing.T) {
	for _, line := range []string{
		`{"plan":0,"horizon":2161}`,
		`{"samples":[0],"step":60,"resource":"memory","horizon":1}`,
		`{"plan":100,"horizon":1,"actual":[1]}`,
		`{"plan":-1,"horizon":10}`,
		`{"horizon":`,
	} {
		var out bytes.Buffer
		if err := run(strings.NewReader(line), &out); err == nil || out.Len() != 0 {
			t.Fatalf("accepted invalid request %s", line)
		}
	}
}
