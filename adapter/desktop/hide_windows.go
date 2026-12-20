// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package desktop

import (
	"os/exec"
	"syscall"
)

// createNoWindow starts a console program without a console.
const createNoWindow = 0x08000000

func hide(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
