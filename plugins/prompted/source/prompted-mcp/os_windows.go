//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	createNewProcessGroup  = 0x00000200
	createNoWindow         = 0x08000000
	createBreakawayFromJob = 0x01000000
)

// Its own process group with no console window, out of the agent app's job when the app allows
// it, so it outlives this server and the agent's turn.
func startDetached(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNewProcessGroup | createNoWindow | createBreakawayFromJob}
	if err := cmd.Start(); err != nil {
		// The app's job does not allow leaving it: start inside it.
		retry := exec.Command(cmd.Path, cmd.Args[1:]...)
		retry.Env, retry.Dir, retry.Stdout, retry.Stderr = cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr
		retry.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNewProcessGroup | createNoWindow}
		if err := retry.Start(); err != nil {
			return err
		}
		go retry.Wait()
		return nil
	}
	go cmd.Wait()
	return nil
}

// The tools it runs are console programs: no window for them.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func stopProcess(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
}

func openBrowser(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	hideWindow(cmd)
	return cmd.Run()
}

// ------------------------------------------------------------------ Windows Credential Manager

var (
	advapi32   = syscall.NewLazyDLL("advapi32.dll")
	credReadW  = advapi32.NewProc("CredReadW")
	credWriteW = advapi32.NewProc("CredWriteW")
	credDelW   = advapi32.NewProc("CredDeleteW")
	credFree   = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func credTarget(site string) *uint16 {
	p, _ := syscall.UTF16PtrFromString("Prompted:" + site)
	return p
}

func credGet(site string) (string, bool) {
	var c *credential
	ok, _, _ := credReadW.Call(uintptr(unsafe.Pointer(credTarget(site))), credTypeGeneric, 0, uintptr(unsafe.Pointer(&c)))
	if ok == 0 || c == nil {
		return "", false
	}
	defer credFree.Call(uintptr(unsafe.Pointer(c)))
	blob := unsafe.Slice(c.CredentialBlob, c.CredentialBlobSize)
	return string(blob), len(blob) > 0
}

func credSet(site, token string) bool {
	blob := []byte(token)
	user, _ := syscall.UTF16PtrFromString(site)
	c := credential{
		Type:               credTypeGeneric,
		TargetName:         credTarget(site),
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	ok, _, _ := credWriteW.Call(uintptr(unsafe.Pointer(&c)), 0)
	return ok != 0
}

func credDelete(site string) {
	credDelW.Call(uintptr(unsafe.Pointer(credTarget(site))), credTypeGeneric, 0)
}
