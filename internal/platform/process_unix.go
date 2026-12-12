//go:build !windows

package platform

import "os/exec"

func ConfigureProcess(*exec.Cmd) {}
