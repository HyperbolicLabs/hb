package ui

import (
	"strings"
	"testing"
)

func TestBannerLayout(t *testing.T) {
	for _, tc := range []struct {
		width   int
		stacked bool
	}{{80, false}, {48, true}, {0, false}} {
		text := banner("v1.0.0", tc.width)
		for _, want := range []string{"Hyperbolic CLI", "v1.0.0", "hb compute discover h100", "hb account key set", "hb compute rent h100", "hb compute ls", "hb --help"} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: missing %q", tc.width, want)
			}
		}
		if strings.Contains(text, brand.Render(logo)+"\n\n") != tc.stacked {
			t.Errorf("width %d: expected stacked=%t:\n%s", tc.width, tc.stacked, text)
		}
	}
}
