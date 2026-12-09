package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// CLIState describes whether the tori command line tool is installed.
type CLIState string

// CLI installation states.
const (
	CLINotInstalled CLIState = "not_installed"
	CLIInstalled    CLIState = "installed"
	CLIOutdated     CLIState = "outdated"
	CLIConflict     CLIState = "conflict"
)

// CLIStatus reports the state of the tori command line link.
type CLIStatus struct {
	State  CLIState `json:"state"`
	Path   string   `json:"path"`
	Target string   `json:"target,omitempty"`
	Exe    string   `json:"exe"`
}

// CLIChanged is broadcast when the command line tool is installed or removed.
var CLIChanged = mygo.NewEvent[CLIStatus]("tori:cli")

var errCLICanceled = errors.New("canceled")

type elevateFunc func(script string, args ...string) error

func defaultCLILinkPath(goos string) (string, error) {
	switch goos {
	case "darwin":
		return "/usr/local/bin/tori", nil
	case "linux":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "bin", "tori"), nil
	default:
		return "", fmt.Errorf("installing the command line tool is not supported on %s", goos)
	}
}

func currentCLIExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Clean(exe), nil
}

func validateCLIExe(exe, goos string) error {
	if goos != "darwin" {
		return nil
	}
	slashed := filepath.ToSlash(exe)
	if strings.Contains(slashed, "/AppTranslocation/") {
		return errors.New("Move Tori.app to Applications before installing the command line tool.")
	}
	if strings.HasPrefix(slashed, "/Volumes/") {
		return errors.New("Move Tori.app out of the disk image into Applications before installing the command line tool.")
	}
	return nil
}

func isToriBinaryPath(p string) bool {
	s := filepath.ToSlash(filepath.Clean(p))
	return strings.HasSuffix(s, "/Tori.app/Contents/MacOS/Tori") ||
		strings.HasSuffix(s, "/Tori Dev.app/Contents/MacOS/Tori Dev")
}

func inspectCLI(exe, linkPath string) CLIStatus {
	fi, err := os.Lstat(linkPath)
	if errors.Is(err, fs.ErrNotExist) {
		return CLIStatus{State: CLINotInstalled, Path: linkPath, Exe: exe}
	}
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return CLIStatus{State: CLIConflict, Path: linkPath, Exe: exe}
	}
	rawTarget, err := os.Readlink(linkPath)
	if err != nil {
		return CLIStatus{State: CLIConflict, Path: linkPath, Exe: exe}
	}
	resolved := rawTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(linkPath), resolved)
	}
	resolved = filepath.Clean(resolved)

	state := CLIConflict
	if resolved == filepath.Clean(exe) {
		state = CLIInstalled
	} else if isToriBinaryPath(resolved) {
		state = CLIOutdated
	}
	return CLIStatus{State: state, Path: linkPath, Target: resolved, Exe: exe}
}

func runAppleScript(script string, args ...string) error {
	cmdArgs := append([]string{"-e", script, "--"}, args...)
	out, err := exec.Command("osascript", cmdArgs...).CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if strings.Contains(msg, "User canceled") || strings.Contains(msg, "(-128)") {
		return errCLICanceled
	}
	if msg != "" {
		return errors.New(msg)
	}
	return err
}

func installCLILink(exe, linkPath, goos string, elevate elevateFunc) error {
	if err := validateCLIExe(exe, goos); err != nil {
		return err
	}
	st := inspectCLI(exe, linkPath)
	if st.State == CLIInstalled {
		return nil
	}
	if st.State == CLIConflict {
		return fmt.Errorf("%s already exists and does not belong to Tori", linkPath)
	}

	dir := filepath.Dir(linkPath)
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		tmp := filepath.Join(dir, fmt.Sprintf(".tori.tmp.%d", os.Getpid()))
		_ = os.Remove(tmp)
		if err = os.Symlink(exe, tmp); err == nil {
			if err = os.Rename(tmp, linkPath); err != nil {
				_ = os.Remove(tmp)
			}
		}
	}
	if err == nil {
		return nil
	}
	if !errors.Is(err, os.ErrPermission) || goos != "darwin" || elevate == nil {
		return err
	}

	const script = `on run argv
	set dir to item 1 of argv
	set src to item 2 of argv
	set dst to item 3 of argv
	do shell script "mkdir -p " & quoted form of dir & " && ln -sfn " & quoted form of src & " " & quoted form of dst with administrator privileges
end run`
	return elevate(script, dir, exe, linkPath)
}

func uninstallCLILink(exe, linkPath, goos string, elevate elevateFunc) error {
	st := inspectCLI(exe, linkPath)
	if st.State == CLINotInstalled {
		return nil
	}
	if st.State == CLIConflict {
		return fmt.Errorf("%s does not belong to Tori", linkPath)
	}
	err := os.Remove(linkPath)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if !errors.Is(err, os.ErrPermission) || goos != "darwin" || elevate == nil {
		return err
	}

	const script = `on run argv
	set dst to item 1 of argv
	do shell script "rm -f " & quoted form of dst with administrator privileges
end run`
	return elevate(script, linkPath)
}

func cliPaths() (exe, linkPath string, err error) {
	linkPath, err = defaultCLILinkPath(runtime.GOOS)
	if err != nil {
		return "", "", err
	}
	exe, err = currentCLIExe()
	if err != nil {
		return "", "", err
	}
	return exe, linkPath, nil
}

// CLIStatus reports whether the tori command line link is installed.
func (st *Settings) CLIStatus() (CLIStatus, error) {
	exe, linkPath, err := cliPaths()
	if err != nil {
		return CLIStatus{}, err
	}
	return inspectCLI(exe, linkPath), nil
}

// InstallCLI creates or updates the tori command line link.
func (st *Settings) InstallCLI() (CLIStatus, error) {
	exe, linkPath, err := cliPaths()
	if err != nil {
		return CLIStatus{}, err
	}
	if err := installCLILink(exe, linkPath, runtime.GOOS, runAppleScript); err != nil {
		cur := inspectCLI(exe, linkPath)
		if errors.Is(err, errCLICanceled) {
			return cur, nil
		}
		return cur, err
	}
	updated := inspectCLI(exe, linkPath)
	_ = CLIChanged.Broadcast(updated)
	return updated, nil
}

// UninstallCLI removes the tori command line link if it belongs to Tori.
func (st *Settings) UninstallCLI() (CLIStatus, error) {
	exe, linkPath, err := cliPaths()
	if err != nil {
		return CLIStatus{}, err
	}
	if err := uninstallCLILink(exe, linkPath, runtime.GOOS, runAppleScript); err != nil {
		cur := inspectCLI(exe, linkPath)
		if errors.Is(err, errCLICanceled) {
			return cur, nil
		}
		return cur, err
	}
	updated := inspectCLI(exe, linkPath)
	_ = CLIChanged.Broadcast(updated)
	return updated, nil
}

func installCLIDialog(win *mygo.Window) {
	exe, linkPath, err := cliPaths()
	if err != nil {
		mygo.Dialog.Error("Can't install the command line tool", err.Error())
		return
	}
	st := inspectCLI(exe, linkPath)
	switch st.State {
	case CLIConflict:
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageWarning,
			Message: "Can't install the command line tool",
			Detail:  st.Path + " already exists and does not belong to Tori.",
			Buttons: []string{"OK"},
		})
	case CLIInstalled:
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageInfo,
			Message: "The tori command line tool is installed",
			Detail:  "Linked at " + st.Path + ". Run tori --help or tori schema from the terminal.",
			Buttons: []string{"OK", "Uninstall"},
		})
		if err != nil || res.Button != 1 {
			return
		}
		if err := uninstallCLILink(exe, linkPath, runtime.GOOS, runAppleScript); err != nil {
			if !errors.Is(err, errCLICanceled) {
				mygo.Dialog.Error("Uninstall failed", err.Error())
			}
			return
		}
		_ = CLIChanged.Broadcast(inspectCLI(exe, linkPath))
	case CLINotInstalled, CLIOutdated:
		if err := validateCLIExe(exe, runtime.GOOS); err != nil {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Parent:  win,
				Type:    mygo.MessageWarning,
				Message: "Can't install the command line tool",
				Detail:  err.Error(),
				Buttons: []string{"OK"},
			})
			return
		}
		action := "Install"
		msg := "Install the tori command line tool?"
		detail := "Creates a link at " + st.Path + " so you and AI agents can use Tori from the terminal."
		if st.State == CLIOutdated {
			action = "Update"
			msg = "Update the tori command line tool?"
			detail = st.Path + " currently points to " + tilde(st.Target) + ". Update it to point to this copy of Tori?"
		}
		res, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageQuestion,
			Message: msg,
			Detail:  detail,
			Buttons: []string{action, "Cancel"},
		})
		if err != nil || res.Button != 0 {
			return
		}
		if err := installCLILink(exe, linkPath, runtime.GOOS, runAppleScript); err != nil {
			if !errors.Is(err, errCLICanceled) {
				mygo.Dialog.Error("Install failed", err.Error())
			}
			return
		}
		_ = CLIChanged.Broadcast(inspectCLI(exe, linkPath))
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  win,
			Type:    mygo.MessageInfo,
			Message: "Installed tori at " + st.Path,
			Detail:  "Run tori --help or tori schema in your terminal.",
			Buttons: []string{"OK"},
		})
	}
}
