package imlimits

import (
	"strings"
	"testing"
)

func TestValidFilename(t *testing.T) {
	cases := []struct {
		name     string
		filename string
		want     bool
	}{
		{name: "simple ascii", filename: "report.pdf", want: true},
		{name: "multiple dots and spaces", filename: "Q4 release notes v1.2.pdf", want: true},
		{name: "cjk and emoji", filename: "产品评审_🚀_终稿.png", want: true},
		{name: "exact 180 ascii runes", filename: strings.Repeat("a", 180), want: true},
		{name: "181 ascii runes rejected", filename: strings.Repeat("a", 181), want: false},
		{name: "128 4-byte runes (512 bytes) allowed", filename: strings.Repeat("😀", 128), want: true},
		{name: "129 4-byte runes (516 bytes) rejected", filename: strings.Repeat("😀", 129), want: false},
		{name: "empty rejected", filename: "", want: false},
		{name: "single dot rejected", filename: ".", want: false},
		{name: "double dot rejected", filename: "..", want: false},
		{name: "leading space rejected", filename: " file.txt", want: false},
		{name: "trailing space rejected", filename: "file.txt ", want: false},
		{name: "forward slash rejected", filename: "dir/file.txt", want: false},
		{name: "backslash rejected", filename: `dir\file.txt`, want: false},
		{name: "invalid utf8 rejected", filename: string([]byte{0xff, 0xfe, '.', 't', 'x', 't'}), want: false},
		{name: "nul control char rejected", filename: "file\x00.txt", want: false},
		{name: "newline control char rejected", filename: "file\n.txt", want: false},
		{name: "del control char rejected", filename: "file\x7f.txt", want: false},
		{name: "unicode zwsp format char rejected", filename: "file\u200b.txt", want: false},
		{name: "unicode rlo bidi spoof char rejected", filename: "safe\u202egnp.exe", want: false},
		{name: "unicode bom format char rejected", filename: "\ufeffreport.txt", want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidFilename(tc.filename); got != tc.want {
				t.Fatalf("ValidFilename(%q) = %v, want %v", tc.filename, got, tc.want)
			}
		})
	}
}
