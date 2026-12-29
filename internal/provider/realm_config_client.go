package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"

	identitypb "git.authwise.com/authwise/apis/authwise/identity/v1alpha1"
	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type heldRealmKey struct{}

// heldRealm is the realm as the server held it just before an update.
type heldRealm struct {
	realm *corepb.Realm
	// carried are the blocks whose unknown fields the write kept.
	carried []string
}

func withHeldRealm(ctx context.Context, realm *corepb.Realm) (context.Context, *heldRealm) {
	held := &heldRealm{realm: realm}
	return context.WithValue(ctx, heldRealmKey{}, held), held
}

// realmConfigClient completes authwise_realm's write of the whole config
// with what its JSON cannot carry: settings this provider version does not
// know. In the authentication policy, which that resource does not own,
// they go back as the server sent them. Anywhere else in config the write
// is refused, since it would erase them.
type realmConfigClient struct {
	identitypb.AuthwiseIdentityServiceClient
}

func (c realmConfigClient) PatchRealm(ctx context.Context, in *identitypb.PatchRealmRequest, opts ...grpc.CallOption) (*corepb.Realm, error) {

	held, ok := ctx.Value(heldRealmKey{}).(*heldRealm)
	if !ok || !slices.Contains(in.GetUpdateMask().GetPaths(), configAttribute) {
		return c.AuthwiseIdentityServiceClient.PatchRealm(ctx, in, opts...)
	}

	var owned, carried []string
	for _, p := range unknownInBlock(held.realm.ProtoReflect(), configAttribute) {
		if p == authenticationPolicyPath || strings.HasPrefix(p, authenticationPolicyPath+".") {
			carried = append(carried, p)
		} else {
			owned = append(owned, p)
		}
	}
	if len(owned) > 0 {
		return nil, fmt.Errorf("nothing was written: %s", unknownRefusal(in.GetName(), owned))
	}

	if len(carried) > 0 {
		in = proto.CloneOf(in)
		if in.GetRealm().GetConfig() == nil {
			in.Realm.Config = &corepb.RealmConfig{}
		}
		in.Realm.Config.Authentication = held.realm.GetConfig().GetAuthentication()
	}
	out, err := c.AuthwiseIdentityServiceClient.PatchRealm(ctx, in, opts...)
	if err == nil {
		held.carried = carried
	}
	return out, err
}

// unknownRefusal says why a write that would erase unknown settings is not
// made, and the ways on.
func unknownRefusal(realm string, paths []string) string {
	return fmt.Sprintf("%s has settings in %s that this provider version does not know, and this change would remove them. "+
		"Upgrade the provider, then plan again. If you do not want those settings, clear them where they were set, such as the console, and apply again.",
		realm, quotePaths(paths))
}
