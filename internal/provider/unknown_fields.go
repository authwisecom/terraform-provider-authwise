package provider

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	guardpb "git.authwise.com/authwise/apis/authwise/guardcontrol/v1alpha1"
	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
)

// A server newer than this provider can answer with settings the provider's
// apis do not have. protobuf keeps those as unknown fields, but the
// conversion to Terraform state drops them, and a block is written whole: an
// update of it would erase settings that no plan ever showed. So the
// provider says when it sees one in a block it writes. Realms go further:
// see realmConfigClient and realmAuthenticationPolicyResource.write.

// writtenBlocks are the blocks of one message that a resource writes whole.
type writtenBlocks struct {
	message proto.Message
	// noun names the kind of object, in the plural.
	noun string
	// paths are the blocks, as dotted proto field paths.
	paths []string
	// consequence replaces the default one.
	consequence string
}

const realmUnknownConsequence = "`authwise_realm` keeps the ones in the authentication policy when it changes the rest of the config, and refuses to change a config that holds others. " +
	"`authwise_realm_authentication_policy` refuses to write a policy that holds any; destroying it clears them with the policy."

const realmsNoun = "realms"

// writtenBlocksByType lists, by Terraform type, the resources that write a
// typed block whole. Left out: blocks that are a free-form Struct, where
// nothing is unknown, blocks no update writes (a domain's config), and
// authwise_guard_tenant_settings, whose mask names single values.
var writtenBlocksByType = map[string]writtenBlocks{
	realmTypeName: {message: &corepb.Realm{}, noun: realmsNoun, paths: []string{configAttribute}, consequence: realmUnknownConsequence},
	"authwise_realm_authentication_policy": {
		message: &corepb.Realm{}, noun: realmsNoun, paths: []string{authenticationPolicyPath}, consequence: realmUnknownConsequence},
	issuerTypeName:           {message: &corepb.Issuer{}, noun: "issuers", paths: []string{configAttribute}},
	"authwise_audience":      {message: &corepb.Audience{}, noun: "audiences", paths: []string{configAttribute}},
	applicationTypeName:      {message: &corepb.Application{}, noun: "applications", paths: []string{configAttribute}},
	signInProviderTypeName:   {message: &corepb.Provider{}, noun: "sign-in providers", paths: []string{configAttribute}},
	factorTypeName:           {message: &corepb.Factor{}, noun: "factors", paths: []string{configAttribute}},
	"authwise_endpoint":      {message: &corepb.Endpoint{}, noun: "endpoints", paths: []string{"auth", "tls"}},
	"authwise_tenant_config": {message: &corepb.Tenant{}, noun: "tenants", paths: []string{configAttribute}},
	guardResourceTypeName:    {message: &guardpb.Resource{}, noun: "Guard resources", paths: []string{portsAttribute}},
}

// unknownFieldPaths returns the dotted path of every message in m, m itself
// at path, that holds a field this build does not know: sorted, each once.
// The field itself has only a number here.
func unknownFieldPaths(m protoreflect.Message, path string) []string {
	var out []string
	walkUnknown(m, path, &out)
	slices.Sort(out)
	return slices.Compact(out)
}

func walkUnknown(m protoreflect.Message, path string, out *[]string) {

	if !m.IsValid() {
		return
	}
	if len(m.GetUnknown()) > 0 {
		*out = append(*out, path)
	}
	if packed, ok := m.Interface().(*anypb.Any); ok {
		// A type this build does not have at all fails the conversion to
		// state with an error of its own.
		if inner, err := packed.UnmarshalNew(); err == nil {
			walkUnknown(inner.ProtoReflect(), path, out)
		}
		return
	}

	eachMessage(m, func(field string, child protoreflect.Message) {
		if path != "" {
			field = path + "." + field
		}
		walkUnknown(child, field, out)
	})
}

// eachMessage calls f with every message m holds directly, list and map
// elements included, and the name of the field that holds it.
func eachMessage(m protoreflect.Message, f func(field string, child protoreflect.Message)) {
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		field := string(fd.Name())
		switch {
		case fd.Message() == nil:
		case fd.IsMap():
			if fd.MapValue().Message() == nil {
				return true
			}
			v.Map().Range(func(_ protoreflect.MapKey, e protoreflect.Value) bool {
				f(field, e.Message())
				return true
			})
		case fd.IsList():
			for i := range v.List().Len() {
				f(field, v.List().Get(i).Message())
			}
		default:
			f(field, v.Message())
		}
		return true
	})
}

// unknownInBlock is unknownFieldPaths of the block at a dotted path of m.
func unknownInBlock(m protoreflect.Message, block string) []string {
	for name := range strings.SplitSeq(block, ".") {
		fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
		if fd == nil || fd.Message() == nil || fd.IsList() || fd.IsMap() {
			return nil
		}
		m = m.Get(fd).Message()
	}
	return unknownFieldPaths(m, block)
}

// quotePaths renders paths for a message.
func quotePaths(paths []string) string {
	return "`" + strings.Join(paths, "`, `") + "`"
}

type unknownFieldsKey struct{}

// unknownFieldsWatch collects what one operation of a resource finds.
type unknownFieldsWatch struct {
	blocks writtenBlocks
	mu     sync.Mutex
	// objects and paths run in parallel: an object and the paths first seen
	// on it.
	objects []string
	paths   [][]string
}

// unknownFieldsSeen makes the warning come once per kind of object and
// block for one configured provider, not once per object.
type unknownFieldsSeen struct {
	mu   sync.Mutex
	said map[string]bool
}

func newUnknownFieldsSeen() *unknownFieldsSeen {
	return &unknownFieldsSeen{said: map[string]bool{}}
}

func (s *unknownFieldsSeen) first(message protoreflect.FullName, paths []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, p := range paths {
		key := string(message) + " " + p
		if !s.said[key] {
			s.said[key] = true
			out = append(out, p)
		}
	}
	return out
}

// interceptor looks through the answers to calls made under a watch.
func (s *unknownFieldsSeen) interceptor(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {

	err := invoker(ctx, method, req, reply, cc, opts...)
	w, watched := ctx.Value(unknownFieldsKey{}).(*unknownFieldsWatch)
	answer, isProto := reply.(proto.Message)
	if err != nil || !watched || !isProto {
		return err
	}

	m := answer.ProtoReflect()
	name := m.Descriptor().FullName()
	if name != w.blocks.message.ProtoReflect().Descriptor().FullName() {
		return nil
	}
	var found []string
	for _, block := range w.blocks.paths {
		found = append(found, unknownInBlock(m, block)...)
	}
	if found = s.first(name, found); len(found) == 0 {
		return nil
	}

	object := w.blocks.noun
	if named, ok := reply.(interface{ GetName() string }); ok {
		object = named.GetName()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.objects, w.paths = append(w.objects, object), append(w.paths, found)
	return nil
}

func (w *unknownFieldsWatch) report(diags *diag.Diagnostics) {

	w.mu.Lock()
	defer w.mu.Unlock()

	consequence := w.blocks.consequence
	if consequence == "" {
		consequence = "Terraform writes such a block whole, so an update that changes it can remove them."
	}
	for i, object := range w.objects {
		diags.AddWarning(
			fmt.Sprintf("this server's %s have settings that this provider version does not know", w.blocks.noun),
			fmt.Sprintf("%s has them in %s, and other objects of its kind may too. The server is newer than the provider, and no plan shows them. %s Upgrade the provider before you change these blocks.",
				object, quotePaths(w.paths[i]), consequence))
	}
}

// watchUnknownFields wraps the resources in writtenBlocksByType.
func watchUnknownFields(ctx context.Context, factories []func() resource.Resource) []func() resource.Resource {

	out := make([]func() resource.Resource, 0, len(factories))
	for _, factory := range factories {
		resp := &resource.MetadataResponse{}
		factory().Metadata(ctx, resource.MetadataRequest{ProviderTypeName: providerTypeName}, resp)
		if blocks, ok := writtenBlocksByType[resp.TypeName]; ok {
			inner := factory
			factory = func() resource.Resource { return &unknownFieldsResource{inner: inner(), blocks: blocks} }
		}
		out = append(out, factory)
	}
	return out
}

var (
	_ resource.ResourceWithConfigure      = &unknownFieldsResource{}
	_ resource.ResourceWithImportState    = &unknownFieldsResource{}
	_ resource.ResourceWithModifyPlan     = &unknownFieldsResource{}
	_ resource.ResourceWithMoveState      = &unknownFieldsResource{}
	_ resource.ResourceWithValidateConfig = &unknownFieldsResource{}
)

// unknownFieldsResource reports the unknown fields its inner resource's
// calls are answered with. Every method forwards.
type unknownFieldsResource struct {
	inner  resource.Resource
	blocks writtenBlocks
}

func (r *unknownFieldsResource) watch(ctx context.Context) (context.Context, *unknownFieldsWatch) {
	w := &unknownFieldsWatch{blocks: r.blocks}
	return context.WithValue(ctx, unknownFieldsKey{}, w), w
}

func (r *unknownFieldsResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

func (r *unknownFieldsResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
}

func (r *unknownFieldsResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (r *unknownFieldsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	if inner, ok := r.inner.(resource.ResourceWithValidateConfig); ok {
		inner.ValidateConfig(ctx, req, resp)
	}
}

func (r *unknownFieldsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if inner, ok := r.inner.(resource.ResourceWithModifyPlan); ok {
		inner.ModifyPlan(ctx, req, resp)
	}
}

func (r *unknownFieldsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	ctx, w := r.watch(ctx)
	r.inner.Create(ctx, req, resp)
	w.report(&resp.Diagnostics)
}

func (r *unknownFieldsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	ctx, w := r.watch(ctx)
	r.inner.Read(ctx, req, resp)
	w.report(&resp.Diagnostics)
}

func (r *unknownFieldsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	ctx, w := r.watch(ctx)
	r.inner.Update(ctx, req, resp)
	w.report(&resp.Diagnostics)
}

func (r *unknownFieldsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.inner.Delete(ctx, req, resp)
}

func (r *unknownFieldsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		inner.ImportState(ctx, req, resp)
		return
	}
	resp.Diagnostics.AddError("import not supported", "this resource cannot be imported")
}

func (r *unknownFieldsResource) MoveState(ctx context.Context) []resource.StateMover {
	if inner, ok := r.inner.(resource.ResourceWithMoveState); ok {
		return inner.MoveState(ctx)
	}
	return nil
}

// discardUnknown removes the unknown fields of m and every message in it.
func discardUnknown(m protoreflect.Message) {
	m.SetUnknown(nil)
	eachMessage(m, func(_ string, child protoreflect.Message) { discardUnknown(child) })
}
