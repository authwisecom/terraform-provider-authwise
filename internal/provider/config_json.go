package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	corepb "git.authwise.com/authwise/apis/authwise/types/core/v1alpha1"
	tfruntime "github.com/activatedio/tfinfra/pkg/tf"
	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// jsonAttribute is a config data source's output: the message's protojson.
const jsonAttribute = "json"

var (
	_ datasource.DataSource                   = &configJSONDataSource{}
	_ datasource.DataSourceWithValidateConfig = &configJSONDataSource{}
)

// configJSONDataSource builds a config message from typed attributes and
// exposes its protojson as `json`, for the resource attributes that hold a
// plain message as JSON (#38): authwise_issuer.config and the like. It is
// the counterpart of the generated config data sources, whose `any` is the
// Any envelope; those are tfinfra's, which refuses oneofs and packs into an
// Any, so these are built here on protoattr. It makes no API call.
//
// Writing the JSON by hand still works. What this adds is a schema: keys in
// snake_case and checked at plan, enum values validated, durations as Go
// strings, and zero values left out of the encoding, as kit leaves them out
// of what it returns.
type configJSONDataSource struct {
	spec configJSONSpec
}

// configJSONSpec is one config data source.
type configJSONSpec struct {
	// typeName is the Terraform type without the provider prefix.
	typeName string
	// message is the config message.
	message proto.Message
	// attribute is the resource attribute the output is written to, for
	// the description ("authwise_issuer.config").
	attribute string
	// description leads the schema description.
	description string
	// descriptions documents fields by dotted path, as protoAttributes.
	descriptions map[string]string
	// omit names top-level fields left out of the schema, because another
	// resource owns them.
	omit map[string]bool
	// reserved names fields, by dotted path, that kit declares but no build
	// acts on, with why: kit refuses a request that sets one, so the plan
	// refuses it first (#54). A false or empty value sets nothing.
	reserved map[string]string
}

func newConfigJSONDataSource(spec configJSONSpec) func() datasource.DataSource {
	return func() datasource.DataSource { return &configJSONDataSource{spec: spec} }
}

func (d *configJSONDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.spec.typeName
}

func (d *configJSONDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {

	md := d.spec.message.ProtoReflect().Descriptor()
	attrs := protoDataSourceAttributes(md, d.withReservedNotes(), d.spec.omit)

	if _, ok := attrs[jsonAttribute]; ok {
		panic(fmt.Sprintf("%s: a field named %q collides with the output", md.FullName(), jsonAttribute))
	}
	attrs[jsonAttribute] = schema.StringAttribute{
		Computed:            true,
		CustomType:          jsontypes.NormalizedType{},
		MarkdownDescription: fmt.Sprintf("The protojson encoding of %s, for `%s`.", md.Name(), d.spec.attribute),
	}

	resp.Schema = schema.Schema{
		MarkdownDescription: withSuffix(d.spec.description, fmt.Sprintf(
			"Builds the %s message and exposes its protojson encoding as `json`, the value `%s` takes. Makes no API calls.\n\n"+
				"When a resource named in its arguments has a change planned, Terraform reads this data source at apply rather than at plan, "+
				"even though every argument is known: `json` shows as (known after apply), and `%s` plans an update that applies as a no-op when nothing else changed. "+
				"The function `provider::authwise::%s` takes the same arguments as an object, returns the same string, and is evaluated at plan: use it to keep those plans quiet (Terraform 1.8 or later).",
			md.Name(), d.spec.attribute, d.spec.attribute, d.spec.typeName)),
		Attributes: attrs,
	}
}

// withReservedNotes is the spec's descriptions with each reserved field's
// refusal said on it.
func (d *configJSONDataSource) withReservedNotes() map[string]string {

	if len(d.spec.reserved) == 0 {
		return d.spec.descriptions
	}

	out := make(map[string]string, len(d.spec.descriptions)+len(d.spec.reserved))
	maps.Copy(out, d.spec.descriptions)
	for p, why := range d.spec.reserved {
		out[p] = withSuffix(out[p], fmt.Sprintf("Not yet supported: no kit build acts on it, so kit refuses it set; it %s.", why))
	}

	return out
}

// ValidateConfig refuses a reserved field set, at plan rather than at
// apply, with kit's reason.
func (d *configJSONDataSource) ValidateConfig(_ context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	for _, r := range d.spec.reservedViolations(req.Config.Raw) {
		resp.Diagnostics.AddAttributeError(r.path, "not yet supported", r.detail)
	}
}

// reservedViolation is a reserved field a config sets.
type reservedViolation struct {
	path   path.Path
	detail string
}

// reservedViolations lists the reserved fields config sets, in path order.
func (s configJSONSpec) reservedViolations(config tftypes.Value) []reservedViolation {

	var out []reservedViolation

	for _, p := range slices.Sorted(maps.Keys(s.reserved)) {

		ap := tftypes.NewAttributePath()
		fp := path.Empty()
		for name := range strings.SplitSeq(p, ".") {
			ap = ap.WithAttributeName(name)
			fp = fp.AtName(name)
		}

		v, _, err := tftypes.WalkAttributePath(config, ap)
		if err != nil {
			// An unset parent block: nothing below it is set.
			continue
		}
		if tv, ok := v.(tftypes.Value); ok && reservedSet(tv) {
			out = append(out, reservedViolation{fp,
				fmt.Sprintf("`%s` is declared but no kit build acts on it, so kit refuses a request that sets it: it %s. Leave it unset.", p, s.reserved[p])})
		}
	}

	return out
}

// reservedSet is kit's test for a reserved field: a known true or a
// non-empty list. False and empty ask for nothing.
func reservedSet(v tftypes.Value) bool {

	if !v.IsKnown() || v.IsNull() {
		return false
	}

	switch {
	case v.Type().Is(tftypes.Bool):
		var b bool
		return v.As(&b) == nil && b
	case v.Type().Is(tftypes.List{}):
		var elems []tftypes.Value
		return v.As(&elems) == nil && len(elems) > 0
	default:
		return true
	}
}

func (d *configJSONDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {

	m := d.spec.message.ProtoReflect().New()
	if err := valueToProto(req.Config.Raw, m); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("invalid %s", m.Descriptor().Name()), err.Error())
		return
	}

	doc, err := configJSON(m.Interface())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("cannot encode %s", m.Descriptor().Name()), err.Error())
		return
	}

	resp.State.Raw = req.Config.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(jsonAttribute), jsontypes.NewNormalizedValue(doc))...)
}

// configJSON is m's protojson, re-encoded so the same message always reads
// as the same string: protojson varies its whitespace from build to build
// on purpose, and encoding/json sorts the keys.
func configJSON(m proto.Message) (string, error) {

	b, err := protojson.Marshal(m)
	if err != nil {
		return "", err
	}
	return tfruntime.SortedJSON(string(b))
}

// The token lifetimes kit resolves tenant, issuer, audience, client: zero
// leaves the field to the next layer out.
var tokenLifetimeDescriptions = map[string]string{
	"access_token_expire_seconds":           "Access token lifetime in seconds. Unset takes the value from the layer above (tenant, issuer, audience, client).",
	"refresh_token_expire_seconds":          "Refresh token idle lifetime in seconds: it slides forward on every rotation. Unset takes the value from the layer above.",
	"refresh_token_absolute_expire_seconds": "Hard cap on a refresh token family in seconds, set once when the family is created. Unset takes the value from the layer above.",
	"cors":                                  "The browser origins allowed to call kit.",
	"cors.allowed_origins":                  "Origins allowed to call kit from a browser.",
	"flow_integration_config":               "The endpoint kit calls during the login flow.",
	"cors.allowed_origins_regexp":           "Origin patterns allowed to call kit from a browser.",
	"flow_integration_config.endpoint_name": "The endpoint's full resource name (`tenants/{t}/endpoints/{e}`).",
}

func withTokenLifetimes(d map[string]string) map[string]string {
	for k, v := range tokenLifetimeDescriptions {
		if _, ok := d[k]; !ok {
			d[k] = v
		}
	}
	return d
}

// configJSONSpecs are the config data sources, one per resource attribute
// that holds a typed message as JSON. DomainConfig has no fields yet, and
// the Guard entities' configs are google.protobuf.Struct, with no schema to
// derive.
var configJSONSpecs = []configJSONSpec{
	{
		typeName:    "issuer_config",
		message:     &corepb.IssuerConfig{},
		attribute:   "authwise_issuer.config",
		description: "An issuer's config: its token lifetimes, CORS, and which realm or realms people sign in to (one of the three provider selectors).",
		descriptions: withTokenLifetimes(map[string]string{
			"account_client_id":                                          "**Deprecated** (kit#1069): leave it out. kit gives every issuer its account page client, in the issuer's account audience (`authwise_issuer.account_client_id`, `account_audience_id`), and refuses a create that sets this and an update that changes it. A stored value is honoured for one more release; an update without it clears it.",
			"single_realm_provider_selector":                             "Every login goes to one realm.",
			"single_realm_provider_selector.realm_name":                  "The realm's full resource name, e.g. `authwise_realm.x.name`.",
			"multi_realm_provider_selector":                              "Identifier-first: the login page asks for an identifier, and ordered rules route it to a realm. kit refuses a selector it could not honour, naming the field.",
			"multi_realm_provider_selector.realm_names":                  "The realms this issuer serves, as full resource names. Every target must name one of them. At most one of them may have `provisioning.self_signup`, and it must be `default_target`'s realm (kit#1148); kit refuses a save that breaks this.",
			"multi_realm_provider_selector.identifier":                   "The identifier screen.",
			"multi_realm_provider_selector.identifier.label":             "The field's label. Unset follows `kind`.",
			"multi_realm_provider_selector.identifier.kind":              "`EMAIL` (the default when unset), `USERNAME` or `ANY`.",
			"multi_realm_provider_selector.rules":                        "Ordered; the first match wins.",
			"multi_realm_provider_selector.rules.name":                   "Unique within the selector, and recorded as `routing_rule` on each login's audit row.",
			"multi_realm_provider_selector.rules.domains":                "Exact (`partner.example`) or subdomain (`*.partner.example`) domains, lower-case A-labels, matched against the part of the identifier after its last `@`.",
			"multi_realm_provider_selector.rules.condition":              "CEL over `identifier`, `local_part` and `domain` returning a bool. With `domains`, both must hold.",
			"multi_realm_provider_selector.rules.target":                 "Where a matching identifier goes.",
			"multi_realm_provider_selector.rules.target.realm_name":      "The realm, one of `realm_names`.",
			"multi_realm_provider_selector.rules.target.provider_name":   "A provider in that realm. Unset, the realm's own selection applies.",
			"multi_realm_provider_selector.default_target":               "Where an identifier that matches no rule goes. Required by kit. Its realm is the only one of `realm_names` that may have `provisioning.self_signup` (kit#1148). To move sign-up to another realm, use two applies: first turn it off in the old realm and point `default_target` at the new one, then turn it on in the new realm.",
			"multi_realm_provider_selector.default_target.realm_name":    "The realm, one of `realm_names`.",
			"multi_realm_provider_selector.default_target.provider_name": "A provider in that realm. Unset, the realm's own selection applies.",
			"multi_realm_provider_selector.served_realm_selection":       "Organization realms (kit#1021): a label selector (`authwise.com/organization-realm=true`) naming more realms of the issuer's own tenant that it serves beside `realm_names`, for recovery and invitation links, SCIM admission and seats. No rule or `default_target` may name a realm through it. kit 1.99.0 or later, which refuses it on any issuer outside the administration tenant.",
			"multi_realm_provider_selector.route_endpoint_name":          "Organization realms (kit#1021): the endpoint (`tenants/{t}/endpoints/{e}`) kit asks, with the identifier's domain only, where an identifier that matches no rule goes, before `default_target`. Requires `served_realm_selection`. kit 1.99.0 or later refuses it outside the administration tenant, and no kit release routes by it yet.",
			"external_provider_selector":                                 "An endpoint decides.",
			"external_provider_selector.endpoint_name":                   "The endpoint's full resource name.",
			"remember_identifiers":                                       "Whether the login page offers \"Continue as b***@acme.com\" after the session has ended, from a cookie on the issuer host holding a digest and a masked display form, never the identifier. Unset means on for an identifier-first issuer (`multi_realm_provider_selector`) and off otherwise; set it to say so either way. The cookie proves nothing: every continue runs the realm's whole plan.",
			"cimd":                                                       "Client ID Metadata Documents (kit#413): whether this issuer accepts an https URL as a `client_id`, fetching the client's registration from the document at that URL, as MCP clients such as Claude do. Unset is off, and an issuer that never set it plans no change.",
			"cimd.enabled":                                               "Accept URL-form `client_id`s. Default false.",
			"cimd.trusted_domains":                                       "The hosts whose documents are accepted, matched exactly against the URL's host: lower case, no port, no wildcard. Required while `enabled`, unless `allow_any_host`: CIMD fails closed, so turning it on never opens the issuer to every host by leaving the list empty.",
			"cimd.allow_any_host":                                        "Accept a document from any https host, the MCP \"open server\" posture: the deliberate way to open the issuer to every host, and the only one. kit refuses it beside a non-empty `trusted_domains`, and refuses `enabled` with neither, at apply.",
			"signing_algorithms":                                         "The issuer's token signing algorithms, in order, as JOSE names: `RS256` and `ES256` (PQ3, kit#129). The first signs every token the issuer issues unless an audience (`access_token_signing_alg`) or an application (`id_token_signed_response_alg`) picks another from the list. kit keeps and rotates a current key for each, and publishes them all in the issuer's JWKS, each with its `alg`. Each name at most once. Unset is `[\"RS256\"]`, which is what every issuer has done until now; kit refuses any other name at apply. An algorithm added here gets its keys in the same write, but kit lets an audience or application choose it, or this list make it the first, only once its key has been published for five minutes; sooner, kit refuses with the time it may be chosen. So adding it and choosing it are two applies. kit refuses taking an algorithm off the list while an audience or application still names it, and names them: unset those first.",
			"persistent_session":                                         "Whether the session cookie survives a browser restart: at sign-in it is re-issued to last the session's remaining absolute lifetime (the realm's `session.absolute`). Default false: the cookie ends when the browser closes, the right answer on shared computers.",
		}),
	},
	{
		typeName:    "realm_config",
		message:     &corepb.RealmConfig{},
		attribute:   "authwise_realm.config",
		description: "A realm's config: provisioning, recovery, bot protection, SMS, sign-up and the default locale. The authentication policy is not part of it: declare an `authwise_realm_authentication_policy`.",
		descriptions: map[string]string{
			"default_locale":                          "The BCP 47 tag the realm writes to its people in when nothing better is known. Unset is no realm default, which is not the same as `en`.",
			"provisioning":                            "How an account comes to exist in the realm.",
			"provisioning.self_signup":                "Let a person create their own account in this realm. An issuer has at most one realm with self sign-up, and it is the issuer's `multi_realm_provider_selector.default_target` (kit#1148); kit refuses a save that would break this, and its error names the issuer and the other realm.",
			"provisioning.password_rule_set":          "The catalog set of password rules the realm follows (kit#890). Unset or empty is `authwise-baseline`; `authwise-strict` is the baseline at 15 characters plus a breached-password check and the last 5 passwords refused (kit#886); `custom` is kit's built-in floor plus `password_validators` alone; any other value must name a set the kit build ships, or kit refuses the write at apply. A name, never a version: a shipped set only strengthens, and only passwords set after a change are checked against it.",
			"provisioning.password_validators":        "The realm's own password rules. With a catalog set they are extras that can only tighten it, merged per type with the strongest winning: the larger `min_length`, the smaller `max_length`, and every `regexp` and `entropy` rule kept. Under `custom` they are the whole policy above the built-in floor.",
			"provisioning.password_validators.type":   "`min_length` (config `min`, at least 8), `max_length` (config `max`, 64 to 256), `regexp` (config `pattern` and `no_match_message`) or `entropy` (config `min_entropy_bits`).",
			"provisioning.password_validators.config": "The validator's settings, as JSON: `jsonencode({ min = 12 })`.",
			"recovery":                     "Whether a person may reset a forgotten password from the login page, and how long the link lives. Absent is off.",
			"bot_protection":               "The challenge an anonymous request must pass before kit sends mail or SMS or creates an account. Absent is off.",
			"bot_protection.mode":          "`OFF` (the default), `ALWAYS`, or `ADAPTIVE`, which kit refuses for now.",
			"bot_protection.site_key":      "The provider's public key, rendered by the login UI.",
			"bot_protection.secret_ref":    "The provider's secret key, for `TURNSTILE`, `HCAPTCHA` and `RECAPTCHA` (reCAPTCHA's legacy secret key), as `{ name = authwise_secret.x.name }`.",
			"bot_protection.endpoint_name": "The endpoint serving AuthwiseBotCheckService, for `ENDPOINT`.",
			"bot_protection.recaptcha_key_type": "The reCAPTCHA key's type: `CHECKBOX` (a v2 checkbox, a visible widget) or `SCORE` (v3, no widget, a score per request). " +
				"Required for `RECAPTCHA`, refused for any other provider. " +
				"A Google Cloud project without billing past Google's free monthly quota answers every token with a static score; kit counts that as a failed check, so the fix is billing on the project.",
			"bot_protection.min_score":   "The lowest score a `SCORE` key's token may carry, 0 to 1; a lower one is refused like a failed check. Unset or 0 is 0.5. Refused for anything but a `SCORE` key.",
			"sms":                        "Where the realm will send an SMS, and how many per destination prefix.",
			"provisioning.scim":          "Let the realm's `authwise_scim_connection`s create users: with it off, a directory's create is refused (403) and only existing users are updated. Default false. kit 1.90.0 or later; an earlier kit refuses it set.",
			"signup":                     "What kit does around a person's own sign-up in this realm (kit#952). Whether sign-up is allowed at all stays `provisioning.self_signup`.",
			"signup.welcome_message":     "Send the `welcome` catalog message once to a person whose account this realm created by their own action: sign-up by form (after the address is proven, when the realm requires that), first sign-in through a federated provider, or accepting an invitation. Never for an account an administrator or SCIM creates, and never twice: the send is recorded on the account. Default false. Takes effect on kit 1.87.0 or later.",
			"signup.offer_second_factor": "End this realm's sign-up with an offer to add a passkey or an authenticator app, which the person may skip (kit#1085). Made once per account, after a sign-up by the person's own action or an accepted invitation, and only where the realm lets a person enroll one of those two factors alone; never a text message. A skip is final. Default false.",
		},
		// email_domains is written only by kit's tenancy-admin listener
		// (SetOrganizationRealmDomains, kit#1021); the admin API refuses it
		// on every realm write, so it has no place in authwise_realm.config.
		omit: map[string]bool{authenticationKey: true, "email_domains": true},
		// kit's reserved ProvisioningPolicy fields
		// (pkg/engine/provisioning/reserved.go), with its reasons.
		reserved: map[string]string{
			"provisioning.admin_direct":                 "awaits an admin-direct credential surface",
			"provisioning.admin_set_permanent_password": "rides `admin_direct`, which has no surface yet",
			"provisioning.allowed_provider_types":       "awaits the per-realm provider policy surface (kit#222)",
		},
	},
	{
		typeName:    "audience_config",
		message:     &corepb.AudienceConfig{},
		attribute:   "authwise_audience.config",
		description: "An audience's config: its token lifetimes, scopes, CORS and Access settings.",
		descriptions: withTokenLifetimes(map[string]string{
			"scopes.openid":                                                "Whether the audience offers OpenID Connect. Unset means true; set false for an audience that must not.",
			"scopes.authorization.include_roles":                           "Grant the audience an automatic `roles` scope, so every token for it carries the `roles` claim with the subject's roles. No effect when the audience has an `authwise_scope` of kind `authorization.roles` of its own: that scope decides. Default false.",
			"scopes.authorization.include_permissions":                     "Grant the audience automatic permission scopes, which turn on the `permissions` claim. The claim is scoped: it carries the permissions the subject holds and the request asked for, never every held permission. With this alone a token carries `permissions: []` until the client requests permission words or an `authorization.permissionGroups` scope; see `authwise_scope.kind`. No effect when the audience has an `authwise_scope` of kind `authorization.permissions` or `authorization.permissionGroups` of its own. Default false.",
			"access_token_claim_scopes":                                    "The OpenID Connect scopes whose claims kit also writes into this audience's access tokens, so an API that validates the bearer can see who called without a userinfo round trip. Any of `profile`, `email` and `phone`, each at most once; kit refuses anything else, or a repeat, at apply. Default empty: the access token carries no profile claims. A claim is copied only when the grant includes its scope, so the access token carries what the ID token for the same grant carries for those scopes, never more.",
			"access_token_signing_alg":                                     "The algorithm that signs this audience's access tokens: one of its issuer's `signing_algorithms` (PQ3, kit#129). Unset is the issuer's default, the first in its list. kit refuses a name not in the issuer's list at apply. Every API that validates these tokens must accept the algorithm first. An algorithm just added to the issuer's list can be chosen five minutes after that apply.",
			"authorization.access.default_resource_expander_endpoint_name": "The endpoint for pull-mode resource-parent expansion when a resource type names none.",
			"authorization.access.default_subject_expander_endpoint_name":  "The endpoint for pull-mode subject-group expansion.",
			"authorization.access.decision_sampling":                       "The percentage of ALLOW decisions recorded as `access.decision` audit events, 0-100. DENY is always recorded.",
		}),
	},
	{
		typeName:    "tenant_config",
		message:     &corepb.TenantConfig{},
		attribute:   "authwise_tenant_config.config",
		description: "A tenant's config: its brand, and the token lifetimes and CORS at the tenant, the outermost layer.",
		descriptions: withTokenLifetimes(map[string]string{
			"branding":                    "The tenant's own brand: what the admin console shows in place of the Authwise emblem, and what outbound mail falls back to when an theme variant has no `main_logo`. **Deprecated:** set it with `authwise_tenant_branding` and leave it out here; kit refuses it here from the release train after 2026.11.3.",
			"branding.display_name":       "The brand's name, which mail shows and sends from (the From name). At most 64 characters on one line, none of `<`, `>` or `\"`.",
			"branding.theme_id":           "The tenant's look: a theme of the tenant (`th-…`), from which mail takes its logo and colour. kit refuses deleting the theme while this names it.",
			"branding.logo_asset_id":      "The id (`as-…`) of an image asset in this tenant, e.g. `authwise_asset_content.logo.asset_id`. kit refuses an id that names no image asset of the tenant, and refuses deleting or emptying the asset while this names it.",
			"branding.logo_dark_asset_id": "The same, for a dark colour scheme. Optional: a reader falls back to `logo_asset_id`. kit refuses it without `logo_asset_id`.",
		}),
	},
	{
		typeName:    "endpoint_auth",
		message:     &corepb.EndpointAuth{},
		attribute:   "authwise_endpoint.auth",
		description: "The credential kit presents on every call to an endpoint, resolved at call time so a secret's new version takes effect without touching the endpoint.",
		descriptions: map[string]string{
			"bearer":             "Sends `authorization: Bearer <token>`.",
			"bearer.token":       "The token, as `{ name = authwise_secret.x.name }`.",
			"basic":              "Sends `authorization: Basic …`.",
			"basic.password":     "The password, as `{ name = authwise_secret.x.name }`.",
			"header":             "Sends `<name>: <value>`, an API-key header.",
			"header.name":        "The header name, lower-cased on the wire.",
			"header.value":       "The value, as `{ name = authwise_secret.x.name }`.",
			"kit_token":          "Sends `authorization: Bearer <token>`, where the token is an access token kit signs from `issuer` for each call. No secret is stored.",
			"kit_token.issuer":   "The issuer's full resource name, of this tenant.",
			"kit_token.audience": "The `aud` claim. Required by kit.",
		},
	},
}

func configJSONDataSources() []func() datasource.DataSource {
	out := make([]func() datasource.DataSource, 0, len(configJSONSpecs))
	for _, s := range configJSONSpecs {
		out = append(out, newConfigJSONDataSource(s))
	}
	return out
}
