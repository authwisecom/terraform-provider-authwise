package acctest_test

import (
	"cmp"
	"slices"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeGuardPorts is how the fake treats a resource's ports
// (guard-control#156, 0aefc77).
type fakeGuardPorts struct {
	// old is a guard-control before v0.42.0. It drops ports from a write
	// as an unknown field; oldMask also accepts a mask that names them,
	// where the real one refuses it.
	old, oldMask bool
	// refuseDelete fails DeleteResource.
	refuseDelete bool
	// lacksCapability is the node that does not report permit-ports.
	lacksCapability string
	// race is run on each resource just before an update of it, as a
	// console's write between the plan and the apply.
	race func(*guardpb.Resource)
	// writes are the ports each write named: nil for one that named none.
	writes []*guardpb.ResourcePorts
}

// checkPorts refuses what guard-control refuses.
func checkPorts(p *guardpb.ResourcePorts) error {
	switch {
	case p.GetEvery() && len(p.GetOnly()) > 0:
		return status.Error(codes.InvalidArgument, "ports: give every or only, not both")
	case p.GetEvery():
		return nil
	case len(p.GetOnly()) == 0:
		return status.Error(codes.InvalidArgument, "ports: must say every: true for every port, or list some under only")
	case len(p.GetOnly()) > 16:
		return status.Error(codes.InvalidArgument, "ports: at most 16 entries")
	}
	return nil
}

// setPortsLocked stores given on r as guard-control does: sorted, each
// once, and absent for every port. Nil given leaves r's ports alone.
func (f *fakeGuardServer) setPortsLocked(r *guardpb.Resource, stored, given *guardpb.ResourcePorts) error {

	f.ports.writes = append(f.ports.writes, given)
	r.Ports = stored
	if given == nil || f.ports.old {
		return nil
	}
	if err := checkPorts(given); err != nil {
		return err
	}
	if given.GetEvery() {
		r.Ports = nil
		return nil
	}
	if n := f.ports.lacksCapability; n != "" {
		return status.Errorf(codes.FailedPrecondition,
			"node %s cannot serve a resource with ports: its agent has not reported the capability permit-ports; upgrade guard on it first", n)
	}
	only := slices.Clone(given.GetOnly())
	compare := func(a, b *guardpb.PortRule) int {
		return cmp.Or(cmp.Compare(a.GetProtocol(), b.GetProtocol()), cmp.Compare(a.GetFrom(), b.GetFrom()), cmp.Compare(a.GetTo(), b.GetTo()))
	}
	slices.SortFunc(only, compare)
	r.Ports = &guardpb.ResourcePorts{Only: slices.CompactFunc(only, func(a, b *guardpb.PortRule) bool { return compare(a, b) == 0 })}
	return nil
}

// patchPortsLocked is an update's ports: only a mask that names them
// changes them, and naming them with none given is refused.
func (f *fakeGuardServer) patchPortsLocked(next, stored *guardpb.Resource, in *guardpb.PatchResourceRequest) error {
	if !slices.Contains(in.GetUpdateMask().GetPaths(), "ports") {
		return f.setPortsLocked(next, stored.GetPorts(), nil)
	}
	if f.ports.old && !f.ports.oldMask {
		return status.Error(codes.InvalidArgument, `update_mask names no such field: "ports"`)
	}
	if in.GetResource().GetPorts() == nil {
		return status.Error(codes.InvalidArgument, "ports: is named by updateMask and not given")
	}
	return f.setPortsLocked(next, stored.GetPorts(), in.GetResource().GetPorts())
}
