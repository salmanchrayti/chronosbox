//go:build !linux

// Package isolation contains experimental, opt-in operating-system isolation
// primitives. A successful namespace bootstrap is not a filesystem sandbox.
package isolation

import "context"

type Report struct {
	Available      bool   `json:"available"`
	UserNamespace  string `json:"user_namespace,omitempty"`
	MountNamespace string `json:"mount_namespace,omitempty"`
	PIDNamespace   string `json:"pid_namespace,omitempty"`
	ParentUserNS   string `json:"parent_user_namespace,omitempty"`
	ParentMountNS  string `json:"parent_mount_namespace,omitempty"`
	ParentPIDNS    string `json:"parent_pid_namespace,omitempty"`
	Reason         string `json:"reason,omitempty"`
	MountsPrivate  bool   `json:"mounts_private"`
}

// Probe reports that Linux namespaces are not available on this platform.
func Probe(context.Context) Report {
	return Report{Reason: "Linux user, mount, and PID namespaces are only available on Linux"}
}
