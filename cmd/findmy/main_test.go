package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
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
	first := tmpDir(false)
	defer os.RemoveAll(first)
	if info, err := os.Stat(first); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private directory: %v %v", info, err)
	}
	captureDir = ""
	second := tmpDir(false)
	defer os.RemoveAll(second)
	defer func() { captureDir = "" }()
	if first == second {
		t.Fatal("invocations share a capture directory")
	}
}

func TestKeepBooleanAssignment(t *testing.T) {
	for _, flag := range []string{"--keep=true", "-keep=true"} {
		opts, positional := parseOpts([]string{flag})
		if !opts.keep || len(positional) != 0 {
			t.Fatalf("%s: %+v, %v", flag, opts, positional)
		}
	}
}

func TestClosedStdoutHelper(t *testing.T) {
	ready := os.Getenv("FINDMY_PIPE_READY")
	if ready == "" {
		return
	}
	stop := captureTerminationSignals()
	defer stop()
	defer finishCaptures()
	dir := tmpDir(false)
	if err := os.WriteFile(filepath.Join(dir, "synthetic.png"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ready, []byte(dir), 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Println("synthetic output")
	time.Sleep(time.Second)
	t.Fatal("closed stdout did not terminate through signal cleanup")
}

func TestClosedStdoutCleansCaptures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ready := filepath.Join(t.TempDir(), "ready")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	defer writer.Close()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestClosedStdoutHelper$")
	cmd.Env = append(os.Environ(), "FINDMY_PIPE_READY="+ready)
	cmd.Stdout = writer
	err = cmd.Run()
	data, readErr := os.ReadFile(ready)
	if readErr != nil {
		t.Fatal(readErr)
	}
	dir := string(data)
	defer os.RemoveAll(dir)
	if _, statErr := os.Stat(dir); !os.IsNotExist(statErr) {
		t.Errorf("closed stdout retained captures: %v", statErr)
	}
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 128+int(syscall.SIGPIPE) {
		t.Fatalf("broken-pipe exit: %v", err)
	}
}

func TestCaptureLifecycleHelper(t *testing.T) {
	if os.Getenv("FINDMY_CAPTURE_TEST") != "1" {
		return
	}
	stop := captureTerminationSignals()
	defer stop()
	defer finishCaptures()
	args := strings.Fields(os.Getenv("FINDMY_CAPTURE_ARGS"))
	opts, _ := parseOpts(args)
	dir := tmpDir(opts.keep)
	shot := filepath.Join(dir, "synthetic.png")
	if err := os.WriteFile(shot, []byte("synthetic capture"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(args) > 0 {
		cleanup(shot, opts.keep)
	}
	fmt.Println(dir)
	for {
		time.Sleep(time.Second)
	}
}
func TestCaptureTerminationAndKeep(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		for _, flag := range []string{"", "--keep=true", "-keep=true"} {
			t.Run(fmt.Sprintf("%d/%s", sig, flag), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCaptureLifecycleHelper$")
				cmd.Env = append(os.Environ(), "FINDMY_CAPTURE_TEST=1", "FINDMY_CAPTURE_ARGS="+flag)
				stdout, err := cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				var stderr strings.Builder
				cmd.Stderr = &stderr
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				line, err := bufio.NewReader(stdout).ReadString(10)
				if err != nil {
					cmd.Wait()
					t.Fatalf("capture readiness: %v %s", err, stderr.String())
				}
				dir := strings.TrimSpace(line)
				defer os.RemoveAll(dir)
				if _, err := os.Stat(filepath.Join(dir, "synthetic.png")); err != nil {
					cmd.Process.Kill()
					cmd.Wait()
					t.Fatalf("capture missing before signal: %v", err)
				}
				if err := cmd.Process.Signal(sig); err != nil {
					t.Fatal(err)
				}
				err = cmd.Wait()
				if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 128+int(sig) {
					t.Fatalf("signal exit: %v, %s", err, stderr.String())
				}
				if flag == "" {
					if _, err := os.Stat(dir); !os.IsNotExist(err) {
						t.Fatalf("capture directory survived interruption: %v", err)
					}
				} else {
					if _, err := os.Stat(filepath.Join(dir, "synthetic.png")); err != nil {
						t.Fatal(err)
					}
					if !strings.Contains(stderr.String(), "screenshots retained in "+dir) {
						t.Fatalf("missing retained path: %s", stderr.String())
					}
				}
			})
		}
	}
}

func TestWatchCommandSignalHelper(t *testing.T) {
	if os.Getenv("FINDMY_WATCH_COMMAND_TEST") != "1" {
		return
	}
	os.Args = []string{"findmy", "watch", "devices"}
	runCommand(func([]string) {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		defer signal.Stop(signals)
		dir := tmpDir(false)
		if err := os.WriteFile(filepath.Join(dir, "synthetic.png"), []byte("synthetic"), 0600); err != nil {
			t.Fatal(err)
		}
		fmt.Println(dir)
		<-signals
		time.Sleep(20 * time.Millisecond)
	})
}
func TestWatchCommandOwnsTermination(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWatchCommandSignalHelper$")
		cmd.Env = append(os.Environ(), "FINDMY_WATCH_COMMAND_TEST=1")
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(stdout).ReadString(10)
		if err != nil {
			cmd.Wait()
			cancel()
			t.Fatal(err)
		}
		dir := strings.TrimSpace(line)
		defer os.RemoveAll(dir)
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		err = cmd.Wait()
		cancel()
		if err != nil {
			t.Errorf("watch interrupted with %v: %v", sig, err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("watch command capture retained: %v", err)
		}
	}
}
