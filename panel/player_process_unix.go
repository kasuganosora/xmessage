//go:build !windows

package panel

import (
	"fmt"
	"os/exec"
	"syscall"
)

// afplay is macOS's built-in audio player. SIGSTOP/SIGCONT are the only
// transport controls it exposes, but they are enough for genuine pause/resume
// without an in-process audio backend.
func startPlayerProcess(path string) (*exec.Cmd, error) {
	if !fileExists("/usr/bin/afplay") {
		return nil, fmt.Errorf("当前平台没有 afplay")
	}
	cmd := exec.Command("/usr/bin/afplay", path)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func pausePlayerProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("播放器未启动")
	}
	return cmd.Process.Signal(syscall.SIGSTOP)
}

func resumePlayerProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return fmt.Errorf("播放器未启动")
	}
	return cmd.Process.Signal(syscall.SIGCONT)
}

func killPlayerProcess(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Signal(syscall.SIGCONT)
		_ = cmd.Process.Kill()
	}
}
