package server

import "testing"

func TestBotProfileSelectsMarianasStrategies(t *testing.T) {
	if got := botProfile("_marianas", "B"); got != "marianas_japan" {
		t.Fatalf("马里亚纳日军应使用专用策略，实际 %s", got)
	}
	if got := botProfile("_marianas", "A"); got != "marianas_us" {
		t.Fatalf("马里亚纳美军应使用专用策略，实际 %s", got)
	}
	for _, faction := range []string{"A", "B"} {
		want := "marianas_us"
		if faction == "B" {
			want = "marianas_japan"
		}
		if got := botProfile("_marianas_historical", faction); got != want {
			t.Fatalf("历史马里亚纳 %s 应使用专用策略 %s，实际 %s", faction, want, got)
		}
	}
	if got := botProfile("_coral_real", "B"); got != "coral_japan" {
		t.Fatalf("珊瑚海日军应使用专用策略 coral_japan，实际 %s", got)
	}
	if got := botProfile("_coral_real", "A"); got != "coral_us" {
		t.Fatalf("珊瑚海美军应使用专用策略 coral_us，实际 %s", got)
	}
	if got := botProfile("_midway", "B"); got != "midway_japan" {
		t.Fatalf("中途岛日军应使用专用策略 midway_japan，实际 %s", got)
	}
	if got := botProfile("_midway", "A"); got != "midway_us" {
		t.Fatalf("中途岛美军应使用专用策略 midway_us，实际 %s", got)
	}
	if got := botProfile("_santa_cruz", "A"); got != "santa_cruz_us" {
		t.Fatalf("圣克鲁斯美军应使用专用策略 santa_cruz_us，实际 %s", got)
	}
	if got := botProfile("_santa_cruz", "B"); got != "santa_cruz_japan" {
		t.Fatalf("圣克鲁斯日军应使用专用策略 santa_cruz_japan，实际 %s", got)
	}
	if got := botProfile("_symmetric", "B"); got != "symmetric_japan" {
		t.Fatalf("对称海域日军应使用专用策略 symmetric_japan，实际 %s", got)
	}
	if got := botProfile("_symmetric", "A"); got != "symmetric_us" {
		t.Fatalf("对称海域美军应使用专用策略 symmetric_us，实际 %s", got)
	}
}
