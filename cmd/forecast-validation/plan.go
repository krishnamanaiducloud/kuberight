package main

import "github.com/kuberight/kuberight/internal/forecast"

func init() {
	budget = func(n, h int) (any, error) { return forecast.PlanHistory(n, h, .9) }
}
