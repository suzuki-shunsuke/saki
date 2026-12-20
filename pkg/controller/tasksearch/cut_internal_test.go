package tasksearch

import (
	"strings"
	"testing"
)

func TestCut(t *testing.T) {
	t.Parallel()
	a := func(n int) string { return strings.Repeat("a", n) }
	tests := []struct {
		name   string
		text   string
		start  int
		length int
		want   string
	}{
		{name: "short", text: "abc", start: 1, length: 1, want: "abc"},
		{name: "200 runes", text: strings.Repeat("\u3042", 200), start: 0, length: 1, want: strings.Repeat("\u3042", 200)},
		{name: "at the head", text: "xx" + a(300), start: 0, length: 2, want: "xx" + a(198) + "…"},
		{name: "at the tail", text: a(300) + "xx", start: 300, length: 2, want: "…" + a(198) + "xx"},
		// start+length/2-100 = 150+2-100 = 52.
		{name: "centred on the middle of the occurrence", text: a(150) + "wxyz" + a(150), start: 150, length: 4, want: "…" + a(98) + "wxyz" + a(98) + "…"},
		{name: "an odd length rounds down", text: a(150) + "xyz" + a(150), start: 150, length: 3, want: "…" + a(99) + "xyz" + a(98) + "…"},
		{name: "an occurrence longer than 200 runes starts at it", text: a(10) + strings.Repeat("b", 250) + a(10), start: 10, length: 250, want: "…" + strings.Repeat("b", 200) + "…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := cut(tt.text, tt.start, tt.length); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
