package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInspectCLI(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Tori.app", "Contents", "MacOS", "Tori")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(binDir, "tori")

	// Not installed
	if st := inspectCLI(exe, link); st.State != CLINotInstalled || st.Path != link || st.Exe != exe {
		t.Fatalf("missing link gave %+v", st)
	}

	// Installed (exact symlink)
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIInstalled || st.Target != exe {
		t.Fatalf("exact symlink gave %+v", st)
	}

	// Installed (relative symlink)
	_ = os.Remove(link)
	rel, err := filepath.Rel(binDir, exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(rel, link); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIInstalled || st.Target != exe {
		t.Fatalf("relative symlink gave %+v", st)
	}

	// Outdated: points to another Tori.app or Tori Dev.app (including broken target)
	for _, oldTarget := range []string{
		filepath.Join(dir, "Other", "Tori.app", "Contents", "MacOS", "Tori"),
		filepath.Join(dir, "Dev", "Tori Dev.app", "Contents", "MacOS", "Tori Dev"),
	} {
		_ = os.Remove(link)
		if err := os.Symlink(oldTarget, link); err != nil {
			t.Fatal(err)
		}
		if st := inspectCLI(exe, link); st.State != CLIOutdated || st.Target != oldTarget {
			t.Fatalf("outdated target %s gave %+v", oldTarget, st)
		}
	}

	// Conflict: foreign symlink
	_ = os.Remove(link)
	if err := os.Symlink("/usr/bin/something-else", link); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIConflict {
		t.Fatalf("foreign symlink gave %+v", st)
	}

	// Conflict: regular file
	_ = os.Remove(link)
	if err := os.WriteFile(link, []byte("not-a-link"), 0o755); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIConflict {
		t.Fatalf("regular file gave %+v", st)
	}
}

func TestInstallAndUninstallCLIDirect(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Tori.app", "Contents", "MacOS", "Tori")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, "nested", "bin", "tori")
	noElevate := func(string, ...string) error {
		t.Fatal("unexpected elevation call")
		return nil
	}

	// Fresh install creates missing parent dir.
	if err := installCLILink(exe, link, "darwin", noElevate); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIInstalled {
		t.Fatalf("after install: %+v", st)
	}

	// Idempotent re-install.
	if err := installCLILink(exe, link, "darwin", noElevate); err != nil {
		t.Fatal(err)
	}

	// Atomic update of stale Tori symlink.
	stale := filepath.Join(dir, "Old", "Tori.app", "Contents", "MacOS", "Tori")
	_ = os.Remove(link)
	if err := os.Symlink(stale, link); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIOutdated {
		t.Fatalf("expected outdated, got %+v", st)
	}
	if err := installCLILink(exe, link, "darwin", noElevate); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLIInstalled {
		t.Fatalf("after update: %+v", st)
	}

	// Uninstall and idempotent re-uninstall.
	if err := uninstallCLILink(exe, link, "darwin", noElevate); err != nil {
		t.Fatal(err)
	}
	if st := inspectCLI(exe, link); st.State != CLINotInstalled {
		t.Fatalf("after uninstall: %+v", st)
	}
	if err := uninstallCLILink(exe, link, "darwin", noElevate); err != nil {
		t.Fatal(err)
	}
}

func TestInstallUninstallCLIConflictRefused(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Tori.app", "Contents", "MacOS", "Tori")
	fileLink := filepath.Join(dir, "tori-file")
	if err := os.WriteFile(fileLink, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installCLILink(exe, fileLink, "darwin", nil); err == nil {
		t.Fatal("install over regular file should fail")
	}
	if err := uninstallCLILink(exe, fileLink, "darwin", nil); err == nil {
		t.Fatal("uninstall of regular file should fail")
	}
	if data, err := os.ReadFile(fileLink); err != nil || string(data) != "keep me" {
		t.Fatalf("conflicting file was modified: %q, %v", data, err)
	}

	foreignLink := filepath.Join(dir, "tori-foreign")
	if err := os.Symlink("/usr/bin/other", foreignLink); err != nil {
		t.Fatal(err)
	}
	if err := installCLILink(exe, foreignLink, "darwin", nil); err == nil {
		t.Fatal("install over foreign symlink should fail")
	}
	if err := uninstallCLILink(exe, foreignLink, "darwin", nil); err == nil {
		t.Fatal("uninstall of foreign symlink should fail")
	}
	if got, err := os.Readlink(foreignLink); err != nil || got != "/usr/bin/other" {
		t.Fatalf("foreign symlink was modified: %q, %v", got, err)
	}
}

func TestValidateCLIExe(t *testing.T) {
	if err := validateCLIExe("/private/var/folders/x/AppTranslocation/123/d/Tori.app/Contents/MacOS/Tori", "darwin"); err == nil {
		t.Fatal("expected AppTranslocation to be refused")
	}
	if err := validateCLIExe("/Volumes/Tori/Tori.app/Contents/MacOS/Tori", "darwin"); err == nil {
		t.Fatal("expected /Volumes/ DMG to be refused")
	}
	if err := validateCLIExe("/Applications/Tori.app/Contents/MacOS/Tori", "darwin"); err != nil {
		t.Fatalf("valid Applications path refused: %v", err)
	}
}

func TestInstallUninstallCLIElevationAndCancel(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0555 does not block root")
	}

	dir := t.TempDir()
	roDir := filepath.Join(dir, "readonly")
	if err := os.MkdirAll(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(roDir, 0o755) })

	exe := filepath.Join(dir, "Tori.app", "Contents", "MacOS", "Tori")
	link := filepath.Join(roDir, "tori")

	// Make roDir read-only so unprivileged install hits EACCES and triggers elevation.
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}

	var gotArgs []string
	err := installCLILink(exe, link, "darwin", func(_ string, args ...string) error {
		gotArgs = args
		return nil
	})
	if err != nil {
		t.Fatalf("elevated install failed: %v", err)
	}
	if want := []string{roDir, exe, link}; !slices.Equal(gotArgs, want) {
		t.Fatalf("elevate args = %v, want %v", gotArgs, want)
	}

	// Cancel during elevation propagates errCLICanceled cleanly.
	err = installCLILink(exe, link, "darwin", func(string, ...string) error {
		return errCLICanceled
	})
	if !errors.Is(err, errCLICanceled) {
		t.Fatalf("expected errCLICanceled, got %v", err)
	}

	// Create a symlink while writable, then lock roDir to test elevated uninstall & cancel.
	if err := os.Chmod(roDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(roDir, 0o555); err != nil {
		t.Fatal(err)
	}

	gotArgs = nil
	err = uninstallCLILink(exe, link, "darwin", func(_ string, args ...string) error {
		gotArgs = args
		return nil
	})
	if err != nil {
		t.Fatalf("elevated uninstall failed: %v", err)
	}
	if want := []string{link}; !slices.Equal(gotArgs, want) {
		t.Fatalf("uninstall elevate args = %v, want %v", gotArgs, want)
	}

	err = uninstallCLILink(exe, link, "darwin", func(string, ...string) error {
		return errCLICanceled
	})
	if !errors.Is(err, errCLICanceled) {
		t.Fatalf("expected errCLICanceled on uninstall, got %v", err)
	}
}
