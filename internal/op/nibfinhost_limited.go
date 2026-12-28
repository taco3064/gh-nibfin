package op

import (
	"github.com/taco3064/gh-nibfin/internal/profile"
	"github.com/taco3064/gh-nibfin/internal/runners"
)

// This file is the station of a registration code that names repositories: it
// runs one customer's jobs with that customer's Claude login, which every
// station of the system user shares (Proposal R5.100). So one system user
// holds either such a station or other stations, never both.

// limitedConnections are the connections of h that are limited to named
// repositories.
func limitedConnections(h runners.HostInstance) []runners.Connection {
	if h.Settings == nil {
		return nil
	}
	conns, err := h.Settings.Connections()
	if err != nil {
		return nil
	}
	var out []runners.Connection
	for _, c := range conns {
		if c.Limited {
			out = append(out, c)
		}
	}
	return out
}

// limitedStation is the instance of the selected profile whose only connection
// is a limited one. There is none when another instance of the system user has
// a unit or jobs, since it would share the login.
func limitedStation(inv *runners.HostInventory) (runners.HostInstance, bool) {
	for i, h := range inv.Hosts {
		if h.Profile != profile.Name() || h.Settings == nil || h.Settings.Worker != "" {
			continue
		}
		conns, err := h.Settings.Connections()
		if err != nil || len(conns) != 1 || !conns[0].Limited {
			continue
		}
		for k, other := range inv.Hosts {
			if k != i && other.NeedsAutostart() {
				return runners.HostInstance{}, false
			}
		}
		return h, true
	}
	return runners.HostInstance{}, false
}

// sharesCustomerLogin reports whether a station of this system user has a
// limited connection.
func sharesCustomerLogin(inv *runners.HostInventory) bool {
	for _, h := range inv.Hosts {
		if len(limitedConnections(h)) > 0 {
			return true
		}
	}
	return false
}

const customerLoginTaken = "a station of this system user runs a customer's named repositories with that customer's Claude login; one system user holds one customer's login, so use another system user"

// loginGuard refuses, before anything is written, a station add that would make
// two owners share the system user's Claude login. code is the given
// registration code, the zero value without one.
func (n *nfHost) loginGuard(code parsedCode) error {
	if !code.limited() {
		if sharesCustomerLogin(n.inv) {
			return Errorf(CodeInvalidArgument, "%s", customerLoginTaken)
		}
		return nil
	}
	const taken = "; a code with named repositories needs a system user of its own, because one system user holds one customer's Claude login, so use another system user"
	for _, h := range n.inv.Hosts {
		if h.User != n.user || h.Profile != profile.Name() {
			if h.NeedsAutostart() || len(limitedConnections(h)) > 0 {
				return Errorf(CodeInvalidArgument, "this system user already has another station%s", taken)
			}
			continue
		}
		if h.Settings == nil {
			continue
		}
		conns, err := h.Settings.Connections()
		if err != nil {
			return Errorf(CodeInvalidArgument, "%s/settings.json: %v; fix or delete it, then run the command again", n.dir(), err)
		}
		other := h.Settings.Worker != ""
		for _, c := range conns {
			if !c.Limited || c.Installation != code.installation || !runners.SameWorker(c.Worker, Nibfin.WorkerURL()) {
				other = true
			}
		}
		if other {
			return Errorf(CodeInvalidArgument, "this station already has another connection%s", taken)
		}
	}
	return nil
}
