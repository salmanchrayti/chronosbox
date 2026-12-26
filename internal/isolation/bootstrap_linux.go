//go:build linux

// Package isolation contains experimental, opt-in operating-system isolation
// primitives. A successful namespace bootstrap is not a filesystem sandbox.
package isolation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const helperEnvironment = "CHRONOSBOX_INTERNAL_NAMESPACE_HELPER"

type Report struct {
	Available      bool   `json:"available"`
	UserNamespace  string `json:"user_namespace,omitempty"`
	MountNamespace string `json:"mount_namespace,omitempty"`
	PIDNamespace   string `json:"pid_namespace,omitempty"`
	ParentUserNS   string `json:"parent_user_namespace,omitempty"`
	ParentMountNS  string `json:"parent_mount_namespace,omitempty"`
	ParentPIDNS    string `json:"parent_pid_namespace,omitempty"`
	MountsPrivate  bool   `json:"mounts_private"`
	Reason         string `json:"reason,omitempty"`
}

// init is a narrowly scoped re-exec entry point. The environment marker is
// supplied only by Probe; the helper never accepts or executes a user command.
func init() {
	if os.Getenv(helperEnvironment) != "1" {
		return
	}
	report, err := namespaceHelper()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

// Probe creates a short-lived child in user, mount, and PID namespaces.
// It does not run a workload, alter the command runner, or claim filesystem
// isolation. Unsupported host policy is returned as Available=false.
func Probe(ctx context.Context) Report {
	parent, err := readNamespaceLinks()
	if err != nil {
		return Report{Reason: fmt.Sprintf("inspect parent namespaces: %v", err)}
	}
	executable, err := os.Executable()
	if err != nil {
		return Report{Reason: fmt.Sprintf("locate helper executable: %v", err)}
	}
	cmd := exec.CommandContext(ctx, executable)
	cmd.Env = append(os.Environ(), helperEnvironment+"=1")
	var helperStderr bytes.Buffer
	cmd.Stderr = &helperStderr
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:                 syscall.CLONE_NEWUSER | syscall.CLONE_NEWNS | syscall.CLONE_NEWPID,
		UidMappings:                []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings:                []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
		GidMappingsEnableSetgroups: false,
	}
	output, err := cmd.Output()
	if err != nil {
		reason := strings.TrimSpace(helperStderr.String())
		if reason == "" {
			reason = strings.TrimSpace(string(output))
		}
		if reason == "" {
			reason = err.Error()
		}
		return Report{Reason: fmt.Sprintf("namespace helper unavailable: %s", reason)}
	}
	var report Report
	if err := json.Unmarshal(output, &report); err != nil {
		return Report{Reason: fmt.Sprintf("decode namespace helper report: %v", err)}
	}
	report.ParentUserNS = parent["user"]
	report.ParentMountNS = parent["mnt"]
	report.ParentPIDNS = parent["pid"]
	report.Available = report.UserNamespace != "" &&
		report.MountNamespace != "" && report.PIDNamespace != "" &&
		report.UserNamespace != report.ParentUserNS &&
		report.MountNamespace != report.ParentMountNS &&
		report.PIDNamespace != report.ParentPIDNS &&
		report.MountsPrivate
	if !report.Available && report.Reason == "" {
		report.Reason = "child namespace verification did not match the requested isolation"
	}
	return report
}

func namespaceHelper() (Report, error) {
	// Prevent mount events in this namespace from propagating to the host.
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return Report{}, fmt.Errorf("make mount propagation private: %w", err)
	}
	links, err := readNamespaceLinks()
	if err != nil {
		return Report{}, err
	}
	return Report{
		UserNamespace:  links["user"],
		MountNamespace: links["mnt"],
		PIDNamespace:   links["pid"],
		MountsPrivate:  true,
	}, nil
}

func readNamespaceLinks() (map[string]string, error) {
	links := make(map[string]string, 3)
	for _, name := range []string{"user", "mnt", "pid"} {
		value, err := os.Readlink("/proc/self/ns/" + name)
		if err != nil {
			return nil, fmt.Errorf("read %s namespace: %w", name, err)
		}
		links[name] = value
	}
	return links, nil
}
