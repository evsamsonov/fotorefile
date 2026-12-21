package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestFormatBytesAndDuration(t *testing.T) {
	t.Run("bytes", func(t *testing.T) {
		cases := []struct {
			in   int64
			want string
		}{
			{in: 0, want: "0 B"},
			{in: 1023, want: "1023 B"},
			{in: 1024, want: "1.0 KiB"},
			{in: 1024 * 1024 * 3 / 2, want: "1.5 MiB"},
		}
		for _, tc := range cases {
			t.Run(tc.want, func(t *testing.T) {
				assert.Equal(t, tc.want, FormatBytes(tc.in))
			})
		}
	})
	t.Run("duration", func(t *testing.T) {
		cases := []struct {
			in   time.Duration
			want string
		}{
			{in: 500 * time.Microsecond, want: "0ms"},
			{in: 250 * time.Millisecond, want: "250ms"},
			{in: 1500 * time.Millisecond, want: "1.50s"},
		}
		for _, tc := range cases {
			t.Run(tc.want, func(t *testing.T) {
				assert.Equal(t, tc.want, FormatDuration(tc.in))
			})
		}
	})
}

func TestPluralAndCount(t *testing.T) {
	t.Run("plural", func(t *testing.T) {
		cases := []struct {
			in   int64
			want string
		}{
			{in: 1, want: "file"},
			{in: 0, want: "files"},
			{in: 2, want: "files"},
		}
		for _, tc := range cases {
			t.Run(tc.want, func(t *testing.T) {
				assert.Equal(t, tc.want, Plural(tc.in, "file", "files"))
			})
		}
	})
	t.Run("count", func(t *testing.T) {
		cases := []struct {
			in   int64
			want string
		}{
			{in: 1, want: "1 file"},
			{in: 3, want: "3 files"},
		}
		for _, tc := range cases {
			t.Run(tc.want, func(t *testing.T) {
				assert.Equal(t, tc.want, Count(tc.in, "file", "files"))
			})
		}
	})
}

func TestTableAlignsByVisibleWidth(t *testing.T) {
	lines := Table(
		[]string{"PATH", "SIZE", "STATE"},
		[][]string{
			{"кириллица", "1.0 KiB", "ok"},
			{"файл.jpg", "12.5 MiB", "needs verify"},
		},
	)
	assert.Equal(t, "PATH       SIZE      STATE", lines[0])
	assert.Equal(t, "кириллица  1.0 KiB   ok", lines[1])
	assert.Equal(t, "файл.jpg   12.5 MiB  needs verify", lines[2])
	sizeCol := visiblePrefix(lines[0], "SIZE")
	assert.Equal(t, sizeCol, visiblePrefix(lines[1], "1.0 KiB"))
	assert.Equal(t, sizeCol, visiblePrefix(lines[2], "12.5 MiB"))
}

func TestStripANSIAndPadRight(t *testing.T) {
	colored := Colorize("ok", ANSIGreen, true)
	assert.Equal(t, "ok", StripANSI(colored))
	assert.Equal(t, 2, VisibleWidth(colored))
	assert.Equal(t, colored+"    ", PadRight(colored, 6))
	assert.Equal(t, 6, VisibleWidth(PadRight(colored, 6)))
}

func visiblePrefix(line, marker string) int {
	before, _, _ := strings.Cut(line, marker)
	return VisibleWidth(before)
}

func TestColorEnabledGate(t *testing.T) {
	cases := []struct {
		name     string
		terminal bool
		noColor  bool
		env      string
		want     bool
	}{
		{name: "terminal", terminal: true, noColor: false, env: "", want: true},
		{name: "pipe", terminal: false, noColor: false, env: "", want: false},
		{name: "flag disables", terminal: true, noColor: true, env: "", want: false},
		{name: "NO_COLOR disables", terminal: true, noColor: false, env: "1", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tc.env)
			assert.Equal(t, tc.want, ColorEnabled(tc.terminal, tc.noColor))
			if !tc.want {
				assert.Equal(t, "ok", Colorize("ok", ANSIGreen, ColorEnabled(tc.terminal, tc.noColor)))
			}
		})
	}
}
