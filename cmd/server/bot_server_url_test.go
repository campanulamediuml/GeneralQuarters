package main

import "testing"

func TestBotServerURL(t *testing.T) {
	for _, item := range []struct {
		listen string
		want   string
	}{
		{listen: ":8100", want: "http://127.0.0.1:8100"},
		{listen: "0.0.0.0:38100", want: "http://127.0.0.1:38100"},
		{listen: "127.0.0.1:9000", want: "http://127.0.0.1:9000"},
	} {
		if got := botServerURL(item.listen); got != item.want {
			t.Errorf("botServerURL(%q)=%q，期望%q", item.listen, got, item.want)
		}
	}
}
