//go:build windows

package panel

import (
	"fmt"
	"os/exec"
)

// Windows has no afplay; the player bar still shows the timeline and the OS
// player owns playback.
func startPlayerProcess(string) (*exec.Cmd, error) {
	return nil, fmt.Errorf("当前平台没有内嵌音频播放器")
}

func pausePlayerProcess(*exec.Cmd) error  { return fmt.Errorf("当前平台不支持暂停") }
func resumePlayerProcess(*exec.Cmd) error { return fmt.Errorf("当前平台不支持继续播放") }
func killPlayerProcess(*exec.Cmd)         {}
