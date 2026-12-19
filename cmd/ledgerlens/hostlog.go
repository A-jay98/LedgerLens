package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"syscall"

	"github.com/a-jay98/ledgerlens/internal/control"
	"github.com/a-jay98/ledgerlens/internal/host"
)

const maxLogBytes = 1 << 20

// updaterLogger logs to stdout and appends to <control>/updater.log, which
// Admin -> Updates shows. The log is rotated once (updater.log.1) at 1 MiB.
func updaterLogger(l host.Layout, stdout io.Writer) (*slog.Logger, func(), error) {
	path := control.Dir{Path: l.ControlDir()}.LogPath()
	if fi, err := os.Stat(path); err == nil && fi.Size() > maxLogBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644) // #nosec G302,G304 -- world-readable by design; fixed path
	if err != nil {
		return nil, nil, err
	}
	return slog.New(slog.NewTextHandler(io.MultiWriter(stdout, f), nil)), func() { _ = f.Close() }, nil
}

// hideInput turns terminal echo off while a secret is typed and returns the
// function that restores it; nil when stdin is not a terminal.
func hideInput(ctx context.Context) func() {
	off := exec.CommandContext(ctx, "stty", "-echo") // #nosec G204 -- fixed argv
	off.Stdin = os.Stdin
	if off.Run() != nil {
		return nil
	}
	return func() {
		on := exec.CommandContext(context.WithoutCancel(ctx), "stty", "echo") // #nosec G204 -- fixed argv
		on.Stdin = os.Stdin
		_ = on.Run()
	}
}
