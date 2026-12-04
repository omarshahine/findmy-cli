package main

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/oshahine/findmy-cli/internal/findmy"
)

func TestReadDetailPopupRestoresSidebarOnSuccessAndFailure(t *testing.T) {
	before := []findmy.TextLine{{Text: "Keys", X: 100, Y: 100, Height: 24}}
	popup := []findmy.TextLine{
		{Text: "Keys", X: 40, Y: 40, Height: 50},
		{Text: "100 Random Road", X: 40, Y: 110, Height: 24},
	}
	for _, tc := range []struct {
		name                          string
		readError, staysOpen, noPopup bool
	}{
		{name: "success"}, {name: "capture error", readError: true},
		{name: "close failed", staysOpen: true}, {name: "no-op click", noPopup: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			escaped, reads := false, 0
			address, err := readDetailPopup(before, "Keys", func() error { return nil }, func() ([]findmy.TextLine, error) {
				reads++
				if reads == 1 && tc.readError {
					return nil, errors.New("capture failed")
				}
				if tc.noPopup || (escaped && !tc.staysOpen) {
					return before, nil
				}
				return popup, nil
			}, func() error { escaped = true; return nil })
			if !escaped || reads != 2 {
				t.Fatalf("cleanup escaped=%v reads=%d", escaped, reads)
			}
			if (err != nil) != (tc.readError || tc.staysOpen) {
				t.Fatalf("err=%v", err)
			}
			if !tc.readError && !tc.noPopup && address != "100 Random Road" {
				t.Fatalf("address=%q", address)
			}
		})
	}
}

func TestParseWatchOptsDefaultsDiffForJSONOnly(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantJSON bool
		wantDiff bool
	}{
		{
			name:     "human output defaults diff off",
			args:     []string{"people"},
			wantJSON: false,
			wantDiff: false,
		},
		{
			name:     "json output defaults diff on",
			args:     []string{"people", "--json"},
			wantJSON: true,
			wantDiff: true,
		},
		{
			name:     "json output can request unchanged heartbeats",
			args:     []string{"people", "--json", "--no-diff"},
			wantJSON: true,
			wantDiff: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts, err := parseWatchOpts(tt.args)
			if err != nil {
				t.Fatalf("parseWatchOpts returned error: %v", err)
			}
			if opts.JSON != tt.wantJSON {
				t.Fatalf("JSON = %v, want %v", opts.JSON, tt.wantJSON)
			}
			if opts.Diff != tt.wantDiff {
				t.Fatalf("Diff = %v, want %v", opts.Diff, tt.wantDiff)
			}
		})
	}
}

func TestParseWatchOptsIntervalKindAndOnce(t *testing.T) {
	opts, err := parseWatchOpts([]string{"--interval=10s", "items", "--once", "--diff"})
	if err != nil {
		t.Fatalf("parseWatchOpts returned error: %v", err)
	}
	if opts.Kind != findmy.WatchItems {
		t.Fatalf("Kind = %q, want %q", opts.Kind, findmy.WatchItems)
	}
	if opts.Interval != 10*time.Second {
		t.Fatalf("Interval = %s, want 10s", opts.Interval)
	}
	if !opts.Once {
		t.Fatal("Once = false, want true")
	}
	if !opts.Diff {
		t.Fatal("Diff = false, want true")
	}
}

func TestParseWatchOptsRejectsNonPositiveInterval(t *testing.T) {
	for _, interval := range []string{"0s", "-1s"} {
		t.Run(interval, func(t *testing.T) {
			if _, err := parseWatchOpts([]string{"people", "--interval=" + interval}); err == nil {
				t.Fatal("parseWatchOpts returned nil error")
			}
		})
	}
}

func TestPrivateCaptureDirectory(t *testing.T) {
	captureDir = ""
	first := tmpDir()
	defer os.RemoveAll(first)
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private directory: %v %v", info, err)
	}
	captureDir = ""
	second := tmpDir()
	defer os.RemoveAll(second)
	defer func() { captureDir = "" }()
	if first == second {
		t.Fatal("invocations share a capture directory")
	}
}
