package provider

import (
	"context"
	"slices"
	"testing"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
)

// addUnknown gives m a field no build has: number 9000, a string.
func addUnknown(m proto.Message) {
	m.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 9000, protowire.BytesType), "new"))
}

func TestUnknownInBlock(t *testing.T) {

	floor, rule := &corepb.Requirement{}, &corepb.AuthenticationRule{Name: "r"}
	addUnknown(floor)
	addUnknown(rule)
	realm := &corepb.Realm{Config: &corepb.RealmConfig{Authentication: &corepb.AuthenticationPolicy{
		Floor: floor, Rules: []*corepb.AuthenticationRule{{Name: "known"}, rule, proto.CloneOf(rule)}}}}
	addUnknown(realm) // outside every block

	want := []string{"config.authentication.floor", "config.authentication.rules"}
	if got := unknownInBlock(realm.ProtoReflect(), "config"); !slices.Equal(got, want) {
		t.Errorf("config: got %v, want %v", got, want)
	}
	if got := unknownInBlock((&corepb.Realm{}).ProtoReflect(), authenticationPolicyPath); got != nil {
		t.Errorf("an empty realm: got %v", got)
	}

	discardUnknown(realm.ProtoReflect())
	if got := unknownFieldPaths(realm.ProtoReflect(), ""); got != nil {
		t.Errorf("after discardUnknown: got %v", got)
	}

	// A factor's config is an Any: what it packs is looked through too.
	inner := &corepb.RealmConfig{}
	addUnknown(inner)
	packed, err := anypb.New(inner)
	if err != nil {
		t.Fatal(err)
	}
	if got := unknownInBlock((&corepb.Factor{Config: packed}).ProtoReflect(), "config"); !slices.Equal(got, []string{"config"}) {
		t.Errorf("packed config: got %v", got)
	}
}

// Every listed type is a resource of the provider, and every path a block of
// its message, so a rename cannot silence the warning.
func TestWrittenBlocks_Exist(t *testing.T) {

	ctx := context.Background()
	watched := map[string]bool{}
	for _, factory := range (&AuthwiseProvider{}).Resources(ctx) {
		r := factory()
		if _, ok := r.(*unknownFieldsResource); !ok {
			continue
		}
		resp := &resource.MetadataResponse{}
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		watched[resp.TypeName] = true
	}
	for typeName, blocks := range writtenBlocksByType {
		if !watched[typeName] {
			t.Errorf("%s is not a resource of the provider", typeName)
		}
		for _, p := range blocks.paths {
			m := blocks.message.ProtoReflect()
			if p == authenticationPolicyPath {
				continue // checked above
			}
			if fd := m.Descriptor().Fields().ByName(protoreflect.Name(p)); fd == nil || fd.Message() == nil {
				t.Errorf("%s: %s has no block %s", typeName, m.Descriptor().FullName(), p)
			}
		}
	}
}

// The warning comes once per kind of object and block.
func TestUnknownFieldsSeen_Once(t *testing.T) {
	s := newUnknownFieldsSeen()
	if got := s.first("Realm", []string{"config"}); !slices.Equal(got, []string{"config"}) {
		t.Errorf("first: got %v", got)
	}
	if got := s.first("Realm", []string{"config", "config.signup"}); !slices.Equal(got, []string{"config.signup"}) {
		t.Errorf("a second realm: got %v", got)
	}
	if got := s.first("Issuer", []string{"config"}); len(got) != 1 {
		t.Errorf("another kind: got %v", got)
	}
}
