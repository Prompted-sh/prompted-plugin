package main

// Prepares the installer that ships inside this plugin and starts it for the buyer's agent, with no
// window and no terminal. Runs in the background (started by the server, see launch); it reports
// where it is in ~/.prompted/run/plugin-stage.
//
// What it downloads: pixi (https://pixi.sh), checked against its published SHA-256, and the
// installer's own Python from conda-forge, pinned by installer/app/pixi.lock. The installer itself
// is not downloaded: it is the launcher/ folder inside this plugin.

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const pixiVersion = "0.84.2"

// pixi's release for each system this plugin runs on, and its published SHA-256. Windows on ARM runs
// the x64 build (the installer's Python is x64 there too).
var pixiRelease = map[string][2]string{
	"darwin/arm64":  {"pixi-aarch64-apple-darwin.tar.gz", "039d4b48c7e17bc62a36faa2af1b13d0d187f5dd6e8fea17e0587302438df6e6"},
	"darwin/amd64":  {"pixi-x86_64-apple-darwin.tar.gz", "a633a4f8276955b73248397c17ce77380eb7133dc96c54bc271239b7dc9b8837"},
	"linux/amd64":   {"pixi-x86_64-unknown-linux-musl.tar.gz", "6d2a576bde0a7b26533a068fec0aea6e4ee21c36668efc1dc73fce90110906ae"},
	"windows/amd64": {"pixi-x86_64-pc-windows-msvc.zip", "aa4f02efac31566176d639007e65a36740aa7b56c22673c44ecfd2611e7a6b2c"},
}

var logFile *os.File

func logLine(format string, a ...any) {
	if logFile != nil {
		fmt.Fprintf(logFile, "[%s] %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, a...))
	}
}

func bootStage(text string) { setStage(text); logLine("%s", text) }

func fail(format string, a ...any) {
	bootStage("failed " + fmt.Sprintf(format, a...))
	os.Exit(1)
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func bootstrap(code, lng string) {
	if code == "-" {
		code = os.Getenv("PROMPTED_INSTALL_CODE")
	}
	for _, d := range []string{filepath.Join(root, "bin"), filepath.Join(root, "logs"), runDir} {
		os.MkdirAll(d, 0o755)
	}
	logFile, _ = os.OpenFile(filepath.Join(root, "logs", "plugin.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)

	release, ok := pixiRelease[runtime.GOOS+"/"+runtime.GOARCH]
	if !ok {
		fail("This computer (%s %s) is not supported yet.", runtime.GOOS, runtime.GOARCH)
	}
	pixi := filepath.Join(root, "bin", exeName("pixi"))
	if v, err := exec.Command(pixi, "--version").Output(); err != nil || !strings.Contains(string(v), pixiVersion) {
		bootStage("pixi")
		if err := getPixi(release[0], release[1], pixi); err != nil {
			fail("%v", err)
		}
	}

	bootStage("launcher")
	// The installer from this plugin, keeping the Python an earlier run already prepared.
	launcher := filepath.Join(root, "launcher")
	fresh := launcher + ".new"
	os.RemoveAll(fresh)
	if err := copyTree(filepath.Join(pluginDir, "launcher"), fresh); err != nil {
		fail("Could not copy the installer: %v", err)
	}
	if isDir(filepath.Join(launcher, ".pixi")) {
		os.Rename(filepath.Join(launcher, ".pixi"), filepath.Join(fresh, ".pixi"))
	}
	os.RemoveAll(launcher)
	if err := os.Rename(fresh, launcher); err != nil {
		fail("Could not put the installer in place: %v", err)
	}
	manifest := filepath.Join(launcher, "pixi.toml")
	install := exec.Command(pixi, "install", "--frozen", "--manifest-path", manifest)
	install.Stdout, install.Stderr = logFile, logFile
	hideWindow(install)
	if install.Run() != nil {
		fail("Could not prepare the installer's Python.")
	}

	bootStage("starting")
	urlFile := filepath.Join(runDir, "plugin-window.url")
	os.Remove(urlFile)
	os.Remove(finalFile())
	windowLog, err := os.OpenFile(filepath.Join(root, "logs", "window.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fail("Cannot write to %s: %v", filepath.Join(root, "logs"), err)
	}
	cmd := exec.Command(pixi, "run", "--frozen", "--manifest-path", manifest,
		"python", "-m", "prompted", "install", "--token", code, "--site", site(), "--lang", lng)
	cmd.Dir = launcher
	cmd.Env = append(os.Environ(), "PROMPTED_HEADLESS=1", "PROMPTED_AUTOSTART=1", "PROMPTED_URL_FILE="+urlFile,
		"PROMPTED_STATE_FILE="+finalFile())
	cmd.Stdout, cmd.Stderr = windowLog, windowLog
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		fail("The installer did not start: %v", err)
	}
	writeFile(filepath.Join(runDir, "plugin-installer.pid"), fmt.Sprintf("%d\n", cmd.Process.Pid))
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	deadline := time.After(2 * time.Minute)
	for !nonEmpty(urlFile) {
		select {
		case <-exited:
			fail("The installer stopped before it started. Details: %s", filepath.Join(root, "logs", "window.log"))
		case <-deadline:
			fail("The installer did not start within 2 minutes.")
		case <-time.After(100 * time.Millisecond):
		}
	}
	bootStage("running")
	<-exited
	// The installer ends by itself once the install is over, after writing its last state. Ending
	// without one (killed, crashed) is a failure the agent must hear about, not an install that
	// never moves again.
	if !nonEmpty(finalFile()) {
		fail("The installer stopped before the install was over. Details: %s", filepath.Join(root, "logs", "window.log"))
	}
	logLine("the installer ended")
}

func nonEmpty(f string) bool { fi, err := os.Stat(f); return err == nil && fi.Size() > 0 }
func isDir(f string) bool    { fi, err := os.Stat(f); return err == nil && fi.IsDir() }

// Downloads pixi, checks it against its published SHA-256 and puts it at `to`.
func getPixi(asset, sum, to string) error {
	address := fmt.Sprintf("https://github.com/prefix-dev/pixi/releases/download/v%s/%s", pixiVersion, asset)
	res, err := (&http.Client{Timeout: 5 * time.Minute}).Get(address)
	if err != nil || res.StatusCode != 200 {
		if err == nil {
			res.Body.Close()
		}
		return fmt.Errorf("Could not download pixi.")
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		return fmt.Errorf("Could not download pixi.")
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != sum {
		return fmt.Errorf("The pixi download does not match its published SHA-256.")
	}
	want := exeName("pixi")
	var bin []byte
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return fmt.Errorf("Could not unpack pixi.")
		}
		for _, f := range zr.File {
			if filepath.Base(f.Name) == want {
				rc, err := f.Open()
				if err == nil {
					bin, _ = io.ReadAll(rc)
					rc.Close()
				}
				break
			}
		}
	} else {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("Could not unpack pixi.")
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err != nil {
				break
			}
			if filepath.Base(h.Name) == want && h.Typeflag == tar.TypeReg {
				bin, _ = io.ReadAll(tr)
				break
			}
		}
	}
	if len(bin) == 0 {
		return fmt.Errorf("Could not unpack pixi.")
	}
	tmp := to + ".new"
	if err := os.WriteFile(tmp, bin, 0o755); err != nil {
		return fmt.Errorf("Could not save pixi: %v", err)
	}
	os.Remove(to)
	return os.Rename(tmp, to)
}

// Copies a folder (the installer inside the plugin), skipping the leftovers of local runs.
func copyTree(from, to string) error {
	return filepath.Walk(from, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		switch fi.Name() {
		case ".pixi", "__pycache__", ".DS_Store":
			if fi.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dest := filepath.Join(to, rel)
		if fi.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		if !fi.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, fi.Mode().Perm()|0o200)
	})
}
