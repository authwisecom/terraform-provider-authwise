package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// guardPortsClient makes sure that a write of a resource's ports took. A
// guard-control older than v0.42.0 does not know the field. It refuses an
// update that names it, but ignores it in a create and serves the resource
// with every port open, so each such write is read back.
type guardPortsClient struct {
	guardpb.GuardControlServiceClient
}

// portsCleanupTimeout bounds removing a resource created without its ports.
const portsCleanupTimeout = 30 * time.Second

// CreateResource deletes the resource it made when the resource does not
// read back with its ports, so that nothing is left open on every port.
func (c guardPortsClient) CreateResource(ctx context.Context, in *guardpb.CreateResourceRequest, opts ...grpc.CallOption) (*guardpb.Resource, error) {

	created, err := c.GuardControlServiceClient.CreateResource(ctx, in, opts...)
	want := in.GetResource().GetPorts()
	if err != nil || len(want.GetOnly()) == 0 {
		return created, err
	}
	out, err := c.readBack(ctx, created.GetName(), want, opts...)
	if err == nil {
		return out, nil
	}

	// The apply may have been cancelled; the resource must go all the same.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), portsCleanupTimeout)
	defer cancel()
	_, delErr := c.DeleteResource(cleanup, &guardpb.DeleteResourceRequest{Name: created.GetName()}, opts...)
	if delErr != nil && status.Code(delErr) != codes.NotFound {
		return nil, fmt.Errorf("%w. Deleting the new resource failed too (%w): %s still exists, is not in the Terraform state, and may give every port. Delete it yourself",
			err, delErr, created.GetName())
	}
	return nil, fmt.Errorf("%w. The new resource was deleted, so nothing is left open", err)
}

// PatchResource sends ports only when the mask names them, and then reads
// them back.
func (c guardPortsClient) PatchResource(ctx context.Context, in *guardpb.PatchResourceRequest, opts ...grpc.CallOption) (*guardpb.Resource, error) {

	want := in.GetResource().GetPorts()
	if !slices.Contains(in.GetUpdateMask().GetPaths(), portsAttribute) {
		if want != nil {
			in = proto.CloneOf(in)
			in.Resource.Ports = nil
		}
		return c.GuardControlServiceClient.PatchResource(ctx, in, opts...)
	}

	updated, err := c.GuardControlServiceClient.PatchResource(ctx, in, opts...)
	if err != nil {
		if unknownPortsField(err) {
			return nil, fmt.Errorf("this Guard server does not support ports: %s is still open on every port, and nothing in this update was saved. Ports need guard-control %s or later (%w)",
				in.GetName(), guardPortsMinimumVersion, err)
		}
		return nil, err
	}
	return c.readBack(ctx, updated.GetName(), want, opts...)
}

// unknownPortsField reports the refusal of a guard-control before v0.42.0,
// which knows no field of that name: `update_mask names no such field:
// "ports"`.
func unknownPortsField(err error) bool {
	msg := status.Convert(err).Message()
	return status.Code(err) == codes.InvalidArgument &&
		strings.Contains(msg, "no such field") && strings.Contains(msg, portsAttribute)
}

// readBack is the resource as it now is, or an error when its ports are not
// the ones written.
func (c guardPortsClient) readBack(ctx context.Context, name string, want *guardpb.ResourcePorts, opts ...grpc.CallOption) (*guardpb.Resource, error) {

	got, err := c.GetResource(ctx, &guardpb.GetResourceRequest{Name: name}, opts...)
	if err != nil {
		return nil, fmt.Errorf("ports were written to %s and could not be read back: %w", name, err)
	}
	wantRules, gotRules := canonicalPortRules(want.GetOnly()), canonicalPortRules(got.GetPorts().GetOnly())
	if slices.EqualFunc(wantRules, gotRules, func(a, b *guardpb.PortRule) bool { return comparePortRules(a, b) == 0 }) {
		return got, nil
	}
	if len(gotRules) == 0 {
		return nil, fmt.Errorf("ports were written to %s and guard-control did not keep them: the resource gives every port, not only %s. Ports need guard-control %s or later",
			name, portRulesText(portRuleValues(wantRules)), guardPortsMinimumVersion)
	}
	return nil, fmt.Errorf("ports were written to %s, and it reads back limited to %s instead", name, portRulesText(portRuleValues(gotRules)))
}

// canonicalPortRules is rules sorted, each once, as guard-control stores
// them.
func canonicalPortRules(rules []*guardpb.PortRule) []*guardpb.PortRule {
	out := slices.Clone(rules)
	slices.SortFunc(out, comparePortRules)
	return slices.CompactFunc(out, func(a, b *guardpb.PortRule) bool { return comparePortRules(a, b) == 0 })
}

func comparePortRules(a, b *guardpb.PortRule) int {
	return cmp.Or(
		cmp.Compare(a.GetProtocol(), b.GetProtocol()),
		cmp.Compare(a.GetFrom(), b.GetFrom()),
		cmp.Compare(a.GetTo(), b.GetTo()),
	)
}

func portRuleValues(rules []*guardpb.PortRule) []portRule {
	out := make([]portRule, 0, len(rules))
	for _, r := range rules {
		out = append(out, portRule{Protocol: r.GetProtocol(), From: r.GetFrom(), To: r.GetTo()})
	}
	return out
}

// portRulesText is rules in words: "tcp 443, udp 5000-5010".
func portRulesText(rules []portRule) string {
	parts := make([]string, 0, len(rules))
	for _, r := range rules {
		if r.From == r.To {
			parts = append(parts, fmt.Sprintf("%s %d", r.Protocol, r.From))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s %d-%d", r.Protocol, r.From, r.To))
	}
	return strings.Join(parts, ", ")
}
