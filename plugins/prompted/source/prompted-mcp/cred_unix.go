//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// The macOS keychain, item "Prompted" with the site as its account. Elsewhere (Linux) there is no
// store every computer has: the login stays in a 0600 file (tokenFile).
func keychain() bool {
	// PROMPTED_KEYCHAIN=off: the tests, which must not touch this computer's own login.
	if runtime.GOOS != "darwin" || os.Getenv("PROMPTED_KEYCHAIN") == "off" {
		return false
	}
	fi, err := os.Stat("/usr/bin/security")
	return err == nil && fi.Mode()&0o111 != 0
}

func credGet(site string) (string, bool) {
	if !keychain() {
		return "", false
	}
	// No login yet is normal: its "not found" stays out of the agent app's log (no Stderr).
	out, err := exec.Command("/usr/bin/security", "find-generic-password", "-s", "Prompted", "-a", site, "-w").Output()
	if err != nil {
		return "", false
	}
	t := strings.TrimSpace(string(out))
	return t, t != ""
}

func credSet(site, token string) bool {
	if !keychain() {
		return false
	}
	return exec.Command("/usr/bin/security", "add-generic-password", "-U", "-s", "Prompted", "-a", site,
		"-l", "Prompted ("+site+")", "-w", token).Run() == nil
}

func credDelete(site string) {
	if keychain() {
		exec.Command("/usr/bin/security", "delete-generic-password", "-s", "Prompted", "-a", site).Run()
	}
}
