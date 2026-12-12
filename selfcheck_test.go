//go:build windows || integration

package main

import (
	"os"
	"testing"
)

func TestPackagedScenario(t *testing.T) {
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		t.Skip("requires the C++ planner")
	}
	if err := selfCheck(t.Context(), exe); err != nil {
		t.Fatal(err)
	}
}
