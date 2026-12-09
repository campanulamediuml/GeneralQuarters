package server

import "testing"

func TestBotProfileSelectsMarianasStrategies(t *testing.T) {
	if got := botProfile("_marianas", "B"); got != "marianas_japan" {
		t.Fatalf("马里亚纳日军应使用专用策略，实际 %s", got)
	}
	if got := botProfile("_marianas", "A"); got != "marianas_us" {
		t.Fatalf("马里亚纳美军应使用专用策略，实际 %s", got)
	}
	if got := botProfile("_coral_real", "B"); got != "coral" {
		t.Fatalf("珊瑚海策略回归：%s", got)
	}
}
