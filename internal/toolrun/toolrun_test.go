package toolrun

import (
	"errors"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestRunLimits(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	sh := func(script string, timeout time.Duration) ([]byte, error) {
		return Run(t.Context(), t.TempDir(), timeout, 100, "sh", "-c", script)
	}
	if out, err := sh("echo hi", 5*time.Second); err != nil || string(out) != "hi\n" {
		t.Errorf("%q, %v", out, err)
	}
	if _, err := sh("exit 3", 5*time.Second); !errors.Is(err, ErrFailed) {
		t.Errorf("failure: %v", err)
	}
	if _, err := sh("sleep 5", 50*time.Millisecond); !errors.Is(err, ErrTimeout) {
		t.Errorf("timeout: %v", err)
	}
	if _, err := sh("while :; do echo 0123456789; done | head -c 1000", 5*time.Second); !errors.Is(err, ErrOutput) {
		t.Errorf("output: %v", err)
	}
	if _, err := Run(t.Context(), t.TempDir(), time.Second, 1, "no-such-program"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("missing: %v", err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	// The cap is set just after the start, hence the pause.
	if out, err := sh("sleep 0.1; ulimit -v", 5*time.Second); err != nil || string(out) != "2097152\n" {
		t.Errorf("memory cap: %q KiB, %v", out, err)
	}
}
