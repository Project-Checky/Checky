package main

import (
	"strings"
	"testing"

	"github.com/Project-Checky/Checky/sdk/sdktest"
)

func TestComments(t *testing.T) {
	t.Parallel()
	report := sdktest.Run(t, plugin, "todo.comments", sdktest.World{
		Config: map[string]any{"many": 2},
		Files: map[string]sdktest.File{
			"shop/cart.go":      {Module: "shop", Text: "package shop\n// TODO: round\n\n// FIXME: tax\n"},
			"shop/order.go":     {Module: "shop", Text: "package shop\n// TODO: ship\n"},
			"shop/cart_test.go": {Module: "shop", Role: "test", Text: strings.Repeat("// TODO\n", 9)},
			"user/user.go":      {Module: "user", Text: "package user\n"},
		},
	})
	if report.Err != nil || len(report.Refused) > 0 {
		t.Fatal(report.Err, report.Refused)
	}
	if len(report.Findings) != 1 || report.Findings[0].GetKey() != "shop/cart.go" || report.Findings[0].GetLocations()[1].GetStart() != 4 {
		t.Errorf("findings: %v", report.Findings)
	}
	if len(report.Metrics) != 2 || report.Metrics[0].GetValue() != 3 || report.Metrics[1].GetValue() != 0 {
		t.Errorf("metrics: %v", report.Metrics)
	}
}
