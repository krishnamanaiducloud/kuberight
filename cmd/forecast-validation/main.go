// Command forecast-validation runs the real KubeRight engine as a stream of
// JSON records. Intended for offline evaluation, never a network service.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/kuberight/kuberight/internal/forecast"
)

type input struct {
	Samples  []float64 `json:"samples,omitempty"`
	Horizon  int       `json:"horizon"`
	Step     int       `json:"step,omitempty"`
	Resource string    `json:"resource,omitempty"`
	Plan     *int      `json:"plan,omitempty"`
}

// The historical runner compiles this file alone against the pinned release.
// That engine did not have a fold-budget API.
var budget func(int, int) (any, error)

func run(in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	enc := json.NewEncoder(out)
	engine := forecast.NewEngine(1)
	for {
		var x input
		if err := dec.Decode(&x); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		var result any
		var err error
		if x.Plan != nil {
			if budget == nil {
				return errors.New("no history planner in the historical engine")
			}
			result, err = budget(*x.Plan, x.Horizon)
		} else {
			result, err = engine.Forecast(context.Background(), forecast.Request{
				Samples: x.Samples, Resource: x.Resource, Horizon: x.Horizon,
				IntervalSeconds: x.Step, ConfidenceLevel: .9,
			})
		}
		if err != nil {
			return err
		}
		if err = enc.Encode(result); err != nil {
			return err
		}
	}
}

func main() {
	if err := run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
