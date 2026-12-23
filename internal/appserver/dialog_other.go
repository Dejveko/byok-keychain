//go:build !windows

package appserver

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
)

var errDialogUnavailable = errors.New("native dialog unavailable")

// SaveFileDialog invokes zenity on Unix desktops, returning errDialogUnavailable when absent
// so callers can fall back to an in-browser file download.
func SaveFileDialog(defaultName, filterLabel, filterPattern string) (string, bool, error) {
	zenityPath, err := exec.LookPath("zenity")
	if err != nil {
		return "", false, errDialogUnavailable
	}
	args := []string{
		"--file-selection",
		"--save",
		"--confirm-overwrite",
		"--title=Export Conversation",
		"--filename=" + defaultName,
	}
	if filterLabel != "" && filterPattern != "" {
		args = append(args, "--file-filter="+filterLabel+" | "+filterPattern)
	}
	var out bytes.Buffer
	cmd := exec.Command(zenityPath, args...)
	cmd.Stdout = &out
	err = cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return "", true, nil
		}
		return "", false, errDialogUnavailable
	}
	chosen := strings.TrimSpace(out.String())
	if chosen == "" {
		return "", true, nil
	}
	return chosen, false, nil
}

// PickFolderDialog invokes zenity on Unix desktops to choose a workspace directory.
func PickFolderDialog(title string) (string, bool, error) {
	zenityPath, err := exec.LookPath("zenity")
	if err != nil {
		return "", false, errDialogUnavailable
	}
	if title == "" {
		title = "Select Workspace Folder"
	}
	var out bytes.Buffer
	cmd := exec.Command(zenityPath, "--file-selection", "--directory", "--title="+title)
	cmd.Stdout = &out
	err = cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return "", true, nil
		}
		return "", false, errDialogUnavailable
	}
	chosen := strings.TrimSpace(out.String())
	if chosen == "" {
		return "", true, nil
	}
	return chosen, false, nil
}
