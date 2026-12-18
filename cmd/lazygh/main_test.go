package main

import "testing"

func TestRunFlags(t *testing.T) {
	for _, args := range [][]string{{"--version"}, {"-h"}} {
		if err := run(args); err != nil {
			t.Errorf("run(%v) = %v", args, err)
		}
	}
	if err := run([]string{"--no-such-flag"}); err == nil {
		t.Error("unknown flag should fail")
	}
}
