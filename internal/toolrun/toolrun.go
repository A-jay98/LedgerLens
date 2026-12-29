// Package toolrun runs the external programs that read uploaded files (poppler,
// tesseract, libheif) under the same limits: a private directory, a minimal
// environment, bounded time, memory and output. The programs have no limits of
// their own and the files they are given are untrusted.
package toolrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

// maxMemory is the address space of one program: several times what a large photo or page needs.
const maxMemory = 2 << 30

var (
	// ErrUnavailable means the program is not installed or may not be run.
	ErrUnavailable = errors.New("program is not available")
	// ErrTimeout means the program ran longer than it may.
	ErrTimeout = errors.New("program timed out")
	// ErrFailed means the program ran and refused its input.
	ErrFailed = errors.New("program failed")
	// ErrOutput means the program printed more than it may.
	ErrOutput = errors.New("program printed too much")
)

// Run executes bin in dir and returns what it printed, at most maxOut bytes.
// It is killed together with any children when timeout or ctx expires. When ctx
// itself ended, its error is returned.
func Run(ctx context.Context, dir string, timeout time.Duration, maxOut int, bin string, args ...string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	//nolint:gosec // bin is operator configuration; args are flags and our own temp paths
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	// One thread: tesseract gains little from more, and its threads spin against
	// each other when the machine is busy, which can make it ten times slower.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "LC_ALL=C.UTF-8", "OMP_THREAD_LIMIT=1"}
	if v := os.Getenv("TESSDATA_PREFIX"); v != "" {
		cmd.Env = append(cmd.Env, "TESSDATA_PREFIX="+v)
	}
	out := &limited{max: maxOut}
	cmd.Stdout, cmd.Stderr = out, &limited{max: 8 << 10}
	err := cmd.Start()
	if err == nil {
		if lerr := limitMemory(cmd.Process.Pid, maxMemory); lerr != nil && !errors.Is(lerr, syscall.ESRCH) {
			slog.WarnContext(ctx, "toolrun: no memory cap", "program", filepath.Base(bin), "err", lerr)
		}
		err = cmd.Wait()
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if cctx.Err() != nil {
		return nil, ErrTimeout
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, os.ErrNotExist), errors.Is(err, os.ErrPermission):
		return nil, fmt.Errorf("%w: %s", ErrUnavailable, filepath.Base(bin))
	case errors.As(err, &ee):
		return nil, fmt.Errorf("%w: %s", ErrFailed, filepath.Base(bin))
	default:
		return nil, fmt.Errorf("run %s: %w", filepath.Base(bin), err)
	}
	if out.over {
		return nil, ErrOutput
	}
	return out.buf.Bytes(), nil
}

// limited keeps the first max bytes and swallows the rest, so a runaway child
// neither fills memory nor blocks on a full pipe.
type limited struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); len(p) > room {
		l.over = true
		if room > 0 {
			l.buf.Write(p[:room])
		}
	} else {
		l.buf.Write(p)
	}
	return len(p), nil
}
