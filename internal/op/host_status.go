package op

import "context"

// HostReport is the runner-host part of status. Each part carries its own
// error; reading it never fails as a whole.
type HostReport struct {
	Host      HostInfo         `json:"host"`
	Memory    MemoryReport     `json:"memory"`
	Providers []ProviderReport `json:"providers"`
	Autostart AutostartReport  `json:"autostart"`
	// NibfinHost is the gh user's nibfin-host on this host.
	NibfinHost *NibfinHostReport `json:"nibfinHost,omitempty"`
}

// AutostartReport is the entry that starts the podman machine at logon (a
// Task Scheduler task on Windows, a LaunchAgent on macOS). Kind is empty on
// the local Linux host, which needs none.
type AutostartReport struct {
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Present bool   `json:"present"`
	// Current is true when the entry is the one station add registers.
	Current bool   `json:"current"`
	Error   *Error `json:"error,omitempty"`
}

// HostInfo is the runner host itself.
type HostInfo struct {
	// Describe names the host, as in the other commands' results.
	Describe string `json:"describe,omitempty"`
	// Machine is the podman machine name; empty for the local Linux host.
	Machine string `json:"machine,omitempty"`
	VMType  string `json:"vmType,omitempty"`
	Running bool   `json:"running"`
	Error   *Error `json:"error,omitempty"`
}

// MemoryReport is the runner host's memory from /proc/meminfo, in kB.
type MemoryReport struct {
	TotalKB     int64  `json:"totalKB"`
	AvailableKB int64  `json:"availableKB"`
	Error       *Error `json:"error,omitempty"`
}

// ProviderReport is one provider's login on the host.
type ProviderReport struct {
	Provider string `json:"provider"`
	LoggedIn bool   `json:"loggedIn"`
	Error    *Error `json:"error,omitempty"`
}

// readProvider reads one provider's login. A provider without a login volume
// is not logged in and runs nothing; otherwise the check runs the image that
// image returns, by digest and without a pull.
func readProvider(ctx context.Context, h runnerHost, p provider, image func() (string, error)) ProviderReport {
	rep := ProviderReport{Provider: p.name}
	has, err := volumeExists(ctx, h, p.volume())
	if err == nil && has {
		var ref string
		if ref, err = image(); err == nil {
			rep.LoggedIn, err = runCheck(ctx, h, p, statusCheckArgs(p, ref))
		}
	}
	if err != nil {
		rep.Error = AsError(err)
	}
	return rep
}
