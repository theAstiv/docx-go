//go:build !unix

package main

import "os/exec"

// killGroup does nothing outside Unix: cancellation kills only the process
// exec started. On Windows soffice.exe starts soffice.bin, which can outlive
// it after a timeout; a service converting many files there should run each
// conversion in a Job object or a container.
func killGroup(*exec.Cmd) {}
