## 0.42.0 (December 30, 2026)

FEATURES:

* **The provider says when a server has settings it does not know.** A server
  newer than the provider can hold settings, set in the console for example,
  that no plan shows. Terraform writes a `config` block whole, so changing
  one could remove them without a word. Now:
  * Reading or writing such an object **warns**, once per kind of object, and
    names the block. This covers the blocks Terraform writes: `config` of a
    realm, issuer, audience, application, sign-in provider, factor and tenant,
    `auth` and `tls` of an endpoint, `ports` of a Guard resource, and a
    realm's authentication policy.
  * **`authwise_realm` keeps such settings in the authentication policy**,
    which it does not manage, when it changes the rest of `config`, and warns
    that it did.
  * **`authwise_realm` refuses to change `config`, and
    `authwise_realm_authentication_policy` refuses to write the policy**, where
    that would remove such settings. Nothing is written. Upgrade the provider,
    or clear the settings where they were set. Destroying the policy still
    clears all of it, with a warning.
  * It protects from this version on: older versions still remove such
    settings.

## 0.41.1 (December 30, 2026)

BUG FIXES:

* **`authwise_theme.stylesheet` is base64, and the examples passed plain CSS.**
  kit stores plain CSS and then can't read it, so a theme made from the
  examples gave sign-in pages without its colours. The examples now use
  `base64encode(...)`, and the attribute's description says so.
  * **If your configuration has plain CSS there, `terraform plan` now fails**
    with an error that names the fix: wrap the value in `base64encode(...)`,
    and the next apply updates the theme in place.
  * The provider converts nothing: the value is sent as written. The two
    schemas, `stylesheet_attributes_schema` and `content_schema`, stay as they
    are.

## 0.41.0 (December 25, 2026)

FEATURES:

* **`authwise_guard_resource` can be limited to ports (tf#95,
  guard-control#156, apis v0.106.0).** Two new arguments:
  * `ports`: the only ports a grant of the resource gives, 1 to 16 rules of
    `protocol` (`tcp` or `udp`), `from` and `to`. A change made in the console
    shows as drift.
  * `every_port = true`: holds the resource open on every port, removing any
    ports it has. The plan shows the ports that go. It is the only way the
    provider clears ports.
  * With neither, Terraform does not manage the ports. A new resource gives
    every port, as before, and an existing one keeps what it has. **Upgrading
    changes no ports, and removing the `ports` line opens nothing**: the plan
    warns that the resource stays limited, and to what.
  * `ports = []`, `every_port = false`, and both arguments together are
    refused.
  * A change that would replace a limited resource is refused when neither
    argument is set, because the new resource would give every port. The
    provider cannot see `-replace`, `terraform taint` or
    `replace_triggered_by`, so set `ports` before using those.
  * After importing a resource that is open on every port, a configuration
    with `every_port = true` plans one change, which records it and changes
    nothing on the server.
* **`auth_issuer` runs Terraform with your own `awctl auth login` (tf#96).**
  Set it, or `AUTHWISE_AUTH_ISSUER`, to the issuer you signed in to. Since
  awctl v0.12.0 each login is kept in a file named for its issuer, and the
  provider went on reading the old single file, so it answered "no valid
  credentials" to a person who had just signed in.
  * Only the login for that issuer is used. One that names another issuer is
    refused.
  * Setting it together with client credentials is refused.
  * With neither, the provider still reads the old `credentials.json`.
* The data sources `authwise_guard_resource` and `authwise_guard_resources`
  read `ports`. Not set, it is every port.
* `authwise_guard_network` reads `require_pq_exchange`,
  `pq_exchange_available`, `pq_exchange_turned_on` and
  `pq_exchange_unable_nodes`, and `authwise_guard_node` reads `pq_exchange`.
  All are read only, on the data sources too.

NOTES:

* **Release train 2026.12.11. Pairs with kit v1.116.0 and apis v0.106.0.**
  `ports` also needs guard-control v0.42.0 or later, as below.
* **`ports` needs guard-control v0.42.0 or later**, and an agent that reports
  `permit-ports` on every node that serves the resource. An older
  guard-control refuses an update that sets ports, and saves nothing of it.
  In a create it ignores them and serves every port, so the provider reads
  ports back after each write and fails the apply when they are missing. A
  resource it was creating is deleted first.

## 0.40.0 (December 20, 2026)

BREAKING CHANGES:

* **kit allows one sign-up realm per issuer, and it must be the issuer's
  default target (tf#94, kit#1148).** The rule is kit's, from kit v1.110.1. The
  provider has no new field: it shows kit's refusal at apply, in kit's own
  words, naming the issuer and the realms.
  * A realm can't turn on `provisioning.self_signup` while an issuer that
    serves it has a different `default_target`, or already has another
    realm with self sign-up.
  * An issuer's `multi_realm_provider_selector` can't serve two or more
    realms with self sign-up, or one that isn't its `default_target`.
  * Only a save that touches `config` is checked; kit never refuses at
    start-up or upgrade, and never refuses a delete. Where an issuer
    already breaks the rule, sign-in goes on working, but kit refuses that
    issuer's next `config` change, and turning on self sign-up in any of
    its realms, until it is fixed.
  * To move sign-up from realm A to realm B, use two applies. First turn it
    off in A and point `default_target` at B, then turn it on in B. In one
    apply, B is saved before the issuer, so kit refuses it.

NOTES:

* **Release train 2026.12.8. Pairs with kit v1.110.1 and apis v0.98.0.**
  No provider change needs a newer kit: on an earlier kit, the saves above
  are accepted as before.

## 0.39.0 (December 11, 2026)

BREAKING CHANGES:

* **The SAML signing switches send an explicit `false` (tf#89, K-34,
  kit#1041, apis v0.91.0).** They are `want_assertions_signed` on
  `authwise_provider_saml`, and `sign_response` and `sign_assertions` on
  `authwise_saml_relying_party_config`.
  * **With provider 0.38.x and earlier, an explicit `false` is silently not
    sent.** kit receives the switch absent. kit v1.100.0 reads absent as
    `true`, so the signature you turned off stays required.
  * **From 0.39.0 an explicit `false` is sent, and kit v1.100.0 refuses it
    unless the other signature is on.** `want_assertions_signed = false`
    needs `want_response_signed = true`. `sign_response = false` needs
    `sign_assertions = true`, written out; `encrypt_assertions` does not
    count. `sign_assertions = false` is accepted while the Response is
    signed. A configuration kit refuses fails at apply, and the error names
    the switch.
  * A configuration that omits them is sent and read back absent, as
    before, which kit v1.100.0 reads as signed.
  * kit v1.100.0's upgrade stores an explicit `false` where a requirement
    was already off. A configuration that omits that switch then plans one
    in-place update to `config`, removing the `false`. Applying it turns
    the signature back on. To keep it off, write the `false` beside the
    other signature.
  * Refreshing a partner's metadata in kit can store an explicit `true`
    that the configuration omits. That too shows as a change to `config`.
    It means the same, and applying it is harmless.
  * **An explicit `false` needs kit v1.100.0 or later.** An earlier kit
    reads it back as absent, so the change shows on every plan.

UPGRADING:

* **Every issuer has its account page's own audience; `config.account_client_id`
  is deprecated (tf#90, kit#1069, apis v0.95.0).** From kit v1.101.0, the first with
  kit#1069, kit creates an audience named `urn:authwise:account` and the
  account page's client in it together with the issuer, and deletes them
  with it. Before, the client sat in the issuer's first audience.
  * `authwise_issuer` and its data sources read the audience back in the
    new `account_audience_id`. `account_client_id` is now set from the
    apply that creates the issuer, not from the first audience's.
  * `authwise_audiences` lists the account audience beside your own. It is
    kit's: it is not managed here, and kit refuses to delete it.
  * An audience whose `display_name` starts `urn:authwise:` is refused.
  * `config.account_client_id` warns at plan. kit refuses a create that
    sets it and an update that changes it. A configuration that still
    carries the stored value keeps applying, and kit honours that value for
    one more release. Remove it: the next apply clears it.

* **`skip_if_device_trusted` is unset, `true` or `false`, and the provider
  now sends an explicit `false` (tf#87, kit#1026, apis v0.90.0).** On a
  realm's floor (`authwise_realm_authentication_policy.floor`) the three
  mean different things from kit v1.100.0, the first with kit#1026: unset
  is no opinion, and each rule's own setting applies; `false` forbids
  "Remember this device" for every rule; `true` lets a rule that asks for it
  skip its factor. Before, an explicit `false` never reached kit, and an
  unset floor vetoed every rule like `false`.
  * A configuration that omits it plans clean: it is sent absent, as before.
    kit#1026 itself changes what that means on the floor: rules that set
    `skip_if_device_trusted = true` start offering "Remember this device"
    under it.
  * A configuration that writes `skip_if_device_trusted = false` (on the
    floor or a rule) shows one in-place update at the first plan after
    upgrading, from null to `false`. On the floor, apply it if you mean the
    veto. That is the behaviour the realm had before kit#1026. Remove the
    line if you meant "no opinion".
  * **An explicit `false` needs kit v1.100.0 or later.** An earlier kit
    reads it back as unset, so that update shows on every plan. Upgrade kit
    first, or leave the attribute out until you do.

FEATURES:

* **Token signing algorithms (tf#91, PQ3, kit#129, apis v0.98.0).** Three
  config fields, each left out by default, so an existing configuration plans
  no change and every token stays RS256:
  * `authwise_issuer.config`'s `signing_algorithms`: the issuer's ordered
    list, `RS256` and `ES256`. The first signs by default.
  * `authwise_audience.config`'s `access_token_signing_alg`, and
    `authwise_application.config`'s `id_token_signed_response_alg` (through
    `data.authwise_interactive_client_config`): one of the issuer's list,
    for that audience's access tokens or that application's ID tokens.
  * kit lets an algorithm be chosen, or made the first, only five minutes
    after its keys are created, and refuses dropping one that an audience
    or application still names. Moving an application therefore takes two
    applies, and going back takes two in the other order. The
    `authwise_issuer_config` example walks through it.
  * Needs kit v1.101.0 (the first with kit#129's
    signing path). An earlier kit refuses `ES256`.

* **`authwise_realm.config`'s `signup.offer_second_factor` (tf#92, SF2,
  kit#1085, apis v0.97.0).** On, the realm ends a person's own sign-up, and
  the acceptance of an invitation, with an offer to add a passkey or an
  authenticator app, which they may skip. Made once per account. Off by
  default. Set it through `data.authwise_realm_config`'s `signup` block.
  Needs kit v1.101.0 (the first with kit#1085).

SECURITY:

* golang.org/x/net v0.64.0, for GO-2026-7051 (CPU exhaustion in IDNA
  processing), which earlier builds call. `govulncheck -mode=binary`
  finds no called advisory in the release binaries.

NOTES:

* **Release train 2026.12.2. Pairs with kit v1.101.0 and apis v0.98.0.**
  The SAML switches need kit v1.100.0 or later. The account page's own
  audience (kit#1069), signing algorithms and `offer_second_factor` need
  v1.101.0.
* Built with Go 1.27.5 (devops#184); the release binaries ship with it.
* The descriptions of `skip_if_device_trusted` say what each value means on
  the floor and on a rule.
* apis v0.86.0 to v0.90.0 also bring kit 1.99.0's two organization-realm
  fields on `authwise_issuer.config`'s
  `multi_realm_provider_selector`: `served_realm_selection` and
  `route_endpoint_name` (kit#1021), now described. kit refuses them outside
  the administration tenant. The realm's `email_domains` is left out of
  `authwise_realm.config`: kit's admin API refuses it on every realm write.
* apis v0.92.0 adds two read-only attributes to `authwise_guard_node` and
  the `authwise_guard_node` and `authwise_guard_nodes` data sources, from
  guard-control v0.36.1: `enforcing`, whether the node's agent said on its
  last poll that it checks each peer against a permit list (null when it did
  not say), and `enforcement`, the same as a state
  (`ENFORCEMENT_STATE_ENFORCING`, `_READY` or `_UNABLE`;
  `_UNSPECIFIED` from an older guard-control). Both follow the agent's polls,
  so an update plans them unknown.
* `authwise_issuer.account_client_id` stays read-only. kit v1.100.0 refuses a
  write that names it (kit#1059); the provider never sends it.

## 0.38.1 (November 24, 2026)

NOTES:

* **Pairs with kit 1.98.0 or later, as 0.38.0 does.** No new minimum: this
  release changes documentation only.

* **`authwise_scope`: what each kind gives a client (tf#84).** The
  `permissions` claim is scoped: it carries the permissions the subject
  holds and the request asked for, never every held permission. The
  example used kind `authorization.permissions` with
  `authwise_scope_access_permissions`, a shape that never fills the claim:
  kit reads a scope's associated permissions only for kind
  `authorization.permissionGroups`. The example now uses that kind. The
  `kind` list says what each kind puts in the token and which scope name
  takes effect, and `auto`, `authwise_scope_access_permissions`, and the
  audience config's `scopes.authorization.include_roles` and
  `include_permissions` are described. A configuration of the old example's
  shape keeps applying as before; change its `kind` to
  `authorization.permissionGroups` to get the claim. Documentation only: no
  schema or behavior changes.

## 0.38.0 (November 21, 2026)

UPGRADING:

* **The SAML trust settings need kit 1.98.0 and a domain list (kit#1010,
  kit#1011).** Through kit 1.97.x, `trust_upstream_email_verified`,
  `link_by_verified_email` and `trust_upstream_amr` had no effect on a
  `saml` provider, and `upstream_acr_map` had no effect on any type. From
  kit 1.98.0 they all work. kit and this provider now refuse
  `trust_upstream_email_verified` or `link_by_verified_email` on a `saml`
  provider without `trusted_email_domains`. A stored SAML provider that
  has either setting and no list keeps signing people in, stating no
  address verified. kit refuses it on its next write, and a `terraform
  apply` that changes the provider is that write. This provider refuses
  such a configuration at plan. Either list the domains the directory is
  the record for, or turn the setting off. On a kit before 1.98.0 the list
  cannot be stored, so turn the setting off there: it had no effect.

BREAKING CHANGES:

* **`authwise_provider` checks its trust settings at plan.** On a `saml`
  provider, `trust_upstream_email_verified = true` or
  `link_by_verified_email = true` without `trusted_email_domains` fails
  `terraform plan`. So does an `upstream_acr_map` key that is empty or a
  malformed `attribute:` form, and an entry that names no level. kit
  refuses each of these on write from 1.98.0.

FEATURES:

* **`authwise_provider`: `trusted_email_domains`** (apis v0.86.0,
  kit#1011, kit 1.98.0 or later). These are the email domains the upstream
  is the directory of record for. On a `saml` provider an address counts
  as stated verified when its domain is listed. That is what
  `trust_upstream_email_verified` and `link_by_verified_email` read there,
  and each is refused without the list. On the other federated types the
  list is optional and narrows which addresses the upstream's own
  `email_verified` counts for. Entries are lowercase domain names, checked
  at plan as kit checks them: no wildcard, `@`, upper case, trailing dot
  or repeat. The list is refused on `usernamePassword`, `magicLink` and
  `passkey`. Removing the line clears it. A write that sets it on a kit
  without the `identity.provider-upstream-trust` install feature is
  refused by name, rather than dropped.
* **`authwise_provider`: `upstream_acr_map` key forms** (kit#1010, kit
  1.98.0 or later). A key is a bare value, compared with the upstream's
  `acr` or the SAML AuthnContextClassRef, or `attribute:<name>=<value>`,
  matched against a SAML attribute or id_token claim. Both forms are
  checked at plan. The docs give the Entra ID recipe, which maps
  `attribute:http://schemas.microsoft.com/claims/authnmethodsreferences=http://schemas.microsoft.com/claims/multipleauthn`
  to the realm's two-factor level.

DOCUMENTATION:

* **`authwise_provider`: its settings are described (tf#82, tf#83).** The
  resource and the `authwise_provider` and `authwise_providers` data
  sources had no description on `trust_upstream_email_verified`,
  `trust_upstream_amr`, `upstream_acr_map`, `link_by_verified_email`,
  `status` or `provider_type`. Each now says what it does, its default,
  which provider types it applies to, and the kit release its behaviour
  needs. For the trust settings, it also says what turning one on costs:
  `trust_upstream_email_verified` makes the upstream's verified address a
  recovery route.

NOTES:

* Pairs with kit 1.98.0 (apis v0.86.0), the first kit to list the
  `identity.provider-upstream-trust` install feature. Checked against kit
  1.98.0 on test01: a `saml` provider with `trusted_email_domains`, both
  email settings and the Entra ID `upstream_acr_map` key applied and then
  planned empty; the list cleared in place; and kit's own refusals come
  through as written. On kit 1.97.x everything works as in 0.37.0, except
  setting `trusted_email_domains`, which is refused by name.

## 0.37.0 (November 20, 2026)

UPGRADING:

* **Role permission sets need kit 1.97.2 or later (kit#1002).**
  `authwise_access_role_access_permissions` creates fine on an earlier kit,
  but kit 1.97.1 and before list a role's permissions under the wrong
  names. Every plan after the first apply then shows a change, and its
  apply fails with `pattern not matched`. On kit 1.97.2 the next refresh
  reads the right names, with no change to configuration or state.

BREAKING CHANGES:

* **`authwise_scope.kind` is checked at plan.** It must be one of the six
  kinds kit knows: `openid`, `authorization.roles`,
  `authorization.permissions`, `authorization.permissionGroups`,
  `authorization.groups` or `authorization.bindings`. The resource's docs
  now say what each one puts in the token. kit stored any other value
  with no effect, so such a scope never did anything, and kit's next
  release refuses it on write. A configuration with another kind now
  fails `terraform plan`. Set the kind the scope was meant to have, or
  remove the scope. A kind kit adds later needs a provider release.

## 0.36.0 (November 19, 2026)

UPGRADING FROM 0.35:

* **Check each root before moving its pin to 0.36.0.** In a scratch
  checkout of the root (so the lock file change is not committed), with
  the version constraint allowing 0.36.0:

  ```sh
  terraform init -backend=false -upgrade && terraform validate
  ```

  `terraform validate` needs no credentials and reports every missing
  required argument below in one run, modules included, one
  `Missing required argument` error each. It does not see an argument
  whose expression evaluates to null (a variable defaulting to null):
  that one fails at `terraform plan`. Nor does it check `token_url`,
  which the provider checks when it configures, at plan.
* **Newly required arguments.** kit refused each of these empty, so a
  configuration kit accepted already sets them; leaving one out used to
  keep the last value silently, and now fails at plan with
  `The argument "<name>" is required`:
  - `authwise_access_condition`: `display_name`, `expression`
  - `authwise_access_permission`: `service`
  - `authwise_application`: `audience_id`, `display_name`, `grant_types`
  - `authwise_asset`: `display_name`, `path`, `mime_type`
  - `authwise_audience`: `display_name`
  - `authwise_endpoint`: `display_name`, `address`
  - `authwise_provider`: `display_name`, `provider_type`
  - `authwise_scope`: `kind`
  - `authwise_secret`: `display_name`
  - `authwise_theme`: `display_name`
  - `authwise_theme_variant`: `display_name`, `theme_id`
  - `authwise_guard_relay_pool`: `slug`

  Write the value the resource has, as `terraform state show` lists it.
  For `grant_types`, that is the grants the application holds now
  (`client_credentials`, for one).
* **An `http://` `token_url` fails at plan** unless `insecure = true`;
  use the `https://` URL.
* **Then run `terraform plan` before the first apply**: optional values
  removed from the configuration are now cleared (see SECURITY and the
  upgrade note under NOTES). A value set outside Terraform on an argument
  the configuration leaves out is cleared at that apply.
* **Deprecated: `config` on `authwise_guard_network`, `authwise_guard_node`,
  `authwise_guard_relay`, `authwise_guard_relay_pool`,
  `authwise_guard_pool_relay` and `authwise_guard_resource`.** It has
  never had an effect: guard-control does not store or return it, so a
  value written there was dropped. Setting it now warns; it will be
  removed in a later release. Remove it from the configuration.

SECURITY:

* **Removing a trust or transport setting from the configuration now turns
  it off (audit T1).** Before, deleting the line planned no change and kit
  or guard-control kept the setting on: deleting
  `link_by_verified_email = true` left the provider linking accounts by
  e-mail, and deleting `insecure = true` left an endpoint on plaintext.
  Every release from 0.1.0 to 0.35.1 has this; each attribute is affected
  from the release that added it. Removing the line now plans an in-place
  update that turns the setting off (`false`) or clears it (null):
  - `authwise_provider`: `link_by_verified_email`,
    `trust_upstream_email_verified`, `trust_upstream_amr` (to `false`) and
    `upstream_acr_map` (cleared)
  - `authwise_endpoint`: `insecure` (to `false`); `tls` and `auth`
    (cleared). Inside a `tls` block that stays, a removed
    `insecure_skip_verify` turns to `false` and a removed `ca_pem`,
    `server_name` or `client_certificate` is cleared.
  - `authwise_scope`: `auto` (to `false`), which put the scope in every
    token unrequested
  - `authwise_application`: `post_logout_redirect_uris` (cleared)
  - `authwise_guard_network`: `pool_fallback` (to `false`), which serves
    the estate pool's relays after the network's own
  - `config` on `authwise_application` (its allowed redirect URIs among
    it), `authwise_provider` and `authwise_factor` (cleared), with the rest
    of the batch under NOTES

  **Before the first apply on 0.36.0, run `terraform plan`**: a setting
  turned on outside Terraform (in the console, with awctl) on a resource
  whose configuration omits it is turned off at that apply. To keep it,
  write it into the configuration first.
* **Arguments kit requires are required in the schema**, `grant_types`
  among them: removing `grant_types` planned no change and left the old
  grants (`client_credentials`, for one) in place. The list is under
  UPGRADING.
* **An `http://` `token_url` is refused unless `insecure = true`.** It sent
  the client secret unencrypted. With `insecure = true` it is allowed and
  warned about for any host that is not loopback.
* **`insecure = true` warns** for an `endpoint` or `guard_endpoint` that is
  not loopback: every call carries the bearer token over plaintext gRPC.
  It is still allowed, for an in-cluster caller dialing a cluster's own
  service address.

FEATURES:

* **`authwise_tenant_home_administration.step_up_condition_id`**: the
  administration audience's step-up condition (`axc-…`), read from the
  tenant's administration entry. It is the `condition_id` a user's or a
  group's `guardcontrol.tenantAdmin` or `guardcontrol.networkAdmin`
  binding there carries. Null for a tenant that has none.
* **New data source: `authwise_install_status`** (tf#77, kit#657). This is the
  install's license state (`absent`, `valid`, `grace`, `expired`, `revoked`
  or `invalid`, with its id, organization, plan, expiry and the key set it
  was checked against) and its registration with the portal that issued
  the license (`enabled`, the last attempt and its result). `registration.payload` is the exact JSON the
  install sends to the portal; an install that cannot reach the portal
  uploads it as is. Only the install's operators may read it: any other
  credential is refused by name, as is a kit that does not serve the call.
  The license itself is kit configuration the operator sets, so there is
  no resource.

BUG FIXES:

* **Removing one of the attributes listed in the upgrade note under NOTES
  from the configuration clears it in place (tf#79).** Only those: every
  other optional attribute still keeps its last value when removed (see
  the note). The listed attributes were optional and computed, so a value taken out of the configuration stayed in the plan
  from state and on the server: it could only be removed by replacing the
  resource. The case that found it was `authwise_access_binding`: turning a
  person's binding into a service account's kept its `condition_id`, which
  kit refuses. Removing one now plans null (`false` for a bool, `0` for
  an integer), and the update clears it on kit or guard-control.

NOTES:

* **Upgrade: the optional values listed below, removed from the
  configuration, are now cleared (tf#79). Run `terraform plan` before the
  first apply on 0.36.0.** The attributes below used to keep their last value when the configuration
  left them out, so a value set in the console, with awctl or by another
  tool stayed in place. They now follow the configuration: **a value set
  outside Terraform and absent from the configuration is removed at the
  next apply**, as an in-place update that sets it to null (`false` for a
  bool, `0` for an integer). To keep such a
  value, write it into the configuration first. A resource whose
  configuration never set them, and whose live value is empty, plans no
  change.
  - `authwise_access_binding`: `condition_id`, `resource_type`,
    `resource_id`, `expires_at`
  - `authwise_access_condition`: `description`
  - `authwise_access_permission`: `description`, `resource_type`
  - `authwise_access_resource_type`: `description`, `endpoint_name`,
    `expansion_mode`, `parent_type`
  - `authwise_access_role`: `description`, `display_name`
  - `authwise_application`: `application_url`, `login_url`,
    `theme_variant_id`, `expires_at`
  - `authwise_application_secret`: `expires_at`
  - `authwise_audience`: `theme_variant_id`
  - `authwise_realm`: `display_name`
  - `authwise_scim_connection`: `provider_id`
  - `authwise_theme`: `content_schema`, `stylesheet`,
    `stylesheet_attributes_schema`
  - `authwise_guard_network`: `display_name`
  - `authwise_guard_node`: `region`
  - `authwise_guard_node_group`: `description`
  - `authwise_guard_relay`: `display_name`, `region`, `ca_cert_pem`
  - `authwise_guard_relay_pool`: `display_name`, `region`
  - `authwise_guard_pool_relay`: `display_name`, `region`, `ca_cert_pem`
  - `authwise_guard_resource`: `display_name`
  - `authwise_guard_trusted_issuer_rule`: `description`, `node_group`,
    `node_name_prefix`
  - and the security settings listed under SECURITY above
  - `labels` on every resource that has it, except
    `authwise_guard_tenant_settings` (cleared)
  - `config` on `authwise_application`, `authwise_audience`,
    `authwise_factor`, `authwise_issuer`, `authwise_provider` and
    `authwise_realm` (cleared). The realm's `authentication` key belongs
    to `authwise_realm_authentication_policy` and is never touched.
  - `authwise_theme`: `content`, `placeholder_content`,
    `placeholder_stylesheet_attributes`, `stylesheet_attributes`;
    `authwise_theme_variant`: `content`, `stylesheet_attributes` (cleared)
  - `authwise_secret`: `description` (cleared)
  - `authwise_endpoint`: `timeout` (cleared: kit's default deadline)
  - `authwise_access_resource_type`: `materialize_lookup_resources` (to
    `false`)
  - `authwise_guard_relay` and `authwise_guard_pool_relay`: `priority`
    (to `0`)

  **68 optional attributes, nested ones included, on 26 resources still
  keep their last value when removed from the configuration**, each for a
  stated reason, and none of them turns on trust, weakens TLS, links
  accounts, skips verification or grants access when kept:
  - the server fills or defaults it when it is left out (statuses,
    `authwise_application.kind` and `token_endpoint_auth_method`,
    `authwise_guard_network.relay_pool`, `authwise_scim_connection`
    `identifier_attribute` and `on_delete`, and the like);
  - changing it replaces the resource (`authwise_issuer.path`,
    `authwise_guard_network.cidr`, and the like);
  - kept, it only narrows or limits (`authwise_guard_tenant_settings`
    `config`, `authwise_guard_trusted_issuer_rule` `max_nodes` and
    `ephemeral`);
  - people, SCIM or node enrollment write it (`authwise_user` profile
    fields and `external_id`, `authwise_guard_node.display_name`);
  - `authwise_service_account.roles`: leaving it out leaves the roles
    alone, by design;
  - `authwise_guard_tenant_settings.labels`: the resource adopts an
    existing tenant, so a configuration that never mentioned labels must
    not clear labels set elsewhere at adoption. Write `labels = {}` to
    clear them;
  - clearing `authwise_guard_relay_pool.default` or
    `authwise_theme_variant.is_default` promotes nothing, so it would
    leave no default: set `false` to do that on purpose;
  - guard-control never stores the `config` of a network, node, relay,
    pool, pool relay or resource, now deprecated (see UPGRADING);
  - `authwise_guard_network.slug` and `authwise_guard_node.endpoint`, held
    for tf#80.

  A test fails when a new optional attribute is neither clearable nor on
  that list with its reason.

* **apis v0.81.0** (from v0.80.0): kit's `GetInstallStatus`. The data
  source needs kit 1.94.0 or later (registration results from 1.95.0);
  kit lists no feature for it, so an earlier kit is known by its
  `Unimplemented` answer. Nothing else changes.
* **tfinfra v0.0.28** (from v0.0.25): the generator's `Clearable`
  behavior, used for tf#79 (v0.0.26), extended to bools, lists, maps,
  JSON documents and nested blocks for the security fixes above (v0.0.27),
  and to durations and integers, with an empty JSON document read back as
  null, for the rest (v0.0.28).
  Nothing else changes in the generated code.
* **`authwise_access_binding` docs: a person's Guard administrative
  role.** In the tenant's administration audience, kit refuses a
  `guardcontrol.tenantAdmin` or `guardcontrol.networkAdmin` binding of a
  user or a group without the step-up condition (`condition_id`) and its
  anchor (`guardcontrol.tenant` or `guardcontrol.network`). A service
  account's binding still carries no condition.
  `authwise_guard_enrolment_grant` writes both for users and groups.
* **Tests: kit's update masks.** The acceptance tests' kit refuses an
  update with no field mask, an empty one, or a path that is not a field
  of the object, as kit's next release does. Every resource passes; an
  update with nothing to change reads the object instead.

## 0.35.1 (November 17, 2026)

BUG FIXES:

* **No whitespace-only update after an out-of-band change to a JSON
  config (tf#78).** When a config was changed outside Terraform
  (`authwise_realm.config`, `authwise_issuer.config` and every other JSON
  attribute), refresh stored kit's value with its keys in protobuf field
  order. A config written with `jsonencode` or a config data source such as
  `authwise_realm_config` sorts its keys, so even once the code matched the
  live config again, the plan showed `# whitespace changes` and an update,
  and deferred everything that read the resource. Refresh now keeps the
  form the value already had in state: sorted when it was sorted, so it
  plans empty. Nothing you wrote is rewritten. A hand-formatted heredoc
  can still plan one whitespace update after an out-of-band change: Terraform plans a
  configured value exactly as written. JSON values inside
  `authwise_realm_authentication_policy` (rule `parameters`) read back
  compact and sorted, in the same form as `jsonencode`.

NOTES:

* tfinfra v0.0.25 (from v0.0.24): only this change. No schema changes,
  and nothing to migrate: a state written by 0.35.0 plans the same.

## 0.35.0 (November 17, 2026)

BREAKING CHANGES:

* **! One vocabulary (kit#968, train 2026.11.4).** An object now has one
  noun everywhere: the console, the API, Terraform and awctl. There are no
  aliases. The OAuth wire names stay (`client_id`, `client_secret`, the
  provider's own `client_id` and `client_secret`), and the ids keep their
  prefixes (`c-…`, `ap-…`).

  | Was | Is |
  | --- | --- |
  | `authwise_client` (resource and data source), `authwise_clients` | `authwise_application`, `authwise_applications` |
  | `authwise_client.client_id` | `authwise_application.application_id` (it is the OAuth `client_id`) |
  | `authwise_client_secret`, `authwise_client_secrets` (`client_secrets`) | `authwise_application_secret`, `authwise_application_secrets` (`application_secrets`) |
  | `client_id`, `client_secret_id` on a secret | `application_id`, `application_secret_id` |
  | `authwise_appearance_profile` (resource and data source), `authwise_appearance_profiles` | `authwise_theme_variant`, `authwise_theme_variants` |
  | `appearance_profile_id` (on the profile, an application, an audience) | `theme_variant_id` |
  | import IDs `…/clients/c-…`, `…/client-secrets/cs-…`, `…/appearance-profiles/ap-…` | `…/applications/c-…`, `…/application-secrets/cs-…`, `…/theme-variants/ap-…` |

  **Upgrading.** Rename the types and attributes in the configuration and
  add a `moved` block for each renamed resource (Terraform 1.8 or later).
  The provider carries the state across, so nothing is destroyed or
  recreated, and an application secret keeps its `secret`:

  ```terraform
  moved {
    from = authwise_client.console
    to   = authwise_application.console
  }

  moved {
    from = authwise_client_secret.ci
    to   = authwise_application_secret.ci
  }

  moved {
    from = authwise_appearance_profile.partners
    to   = authwise_theme_variant.partners
  }
  ```

  The next plan should show the moves and no other change. An audience's
  `appearance_profile_id` becomes `theme_variant_id` in place: rename it in
  the configuration and the refresh reads the value back. On an older
  Terraform, remove the old addresses from state (`terraform state rm`) and
  import the new ones with `import` blocks. An application secret
  imported that way has no `secret` until a `keepers` change creates a new
  one, so prefer `moved`.

  **Where the move was exercised.** With the Terraform CLI, on a real
  state written by provider 0.21.1 before the rename (Authwise's test01
  install, on kit's v1.87.0 line): an application, a confidential
  application and its secret moved with `Plan: 0 to add, 0 to change, 0
  to destroy`, and the secret kept its id and value. 0.21.1 and 0.34.0
  write the same attributes for all three former types. The theme-variant move from `authwise_appearance_profile` is
  covered by the provider's tests only: test01 has no appearance profile
  in Terraform.

  **Kept names.** `authwise_interactive_client_config`, the data source
  that builds an application's `config`, keeps its name: kit keeps the
  names of the config messages packed into `Any`, because their type URLs
  are stored in rows already written. The OAuth wire names stay as well:
  `client_id`, `client_secret`, `account_client_id` in an issuer's config,
  and the provider's own `client_id` and `client_secret`.

  **Not renamed yet.** `authwise_guard_enrolment_grant` keeps its
  British spelling in this release. guard-control renames its Enrolment
  names to Enrollment in a later release train (2026.11.5), and the
  provider follows in a later release with its own `moved` support and
  upgrade notes. Nothing changes for it in 0.35.0.

* **! The permissions renamed with them.** kit renames them in every
  tenant's catalog (its migration 020): `identity.clients.*` is
  `identity.applications.*`, `identity.clientSecrets.*` is
  `identity.applicationSecrets.*` (and `identity.clientSecrets.mint` is
  `identity.applicationSecrets.create`), `identity.appearanceProfiles.*` is
  `identity.themeVariants.*`, and `tenancy.serviceAccounts.mintSecret` is
  `tenancy.serviceAccounts.createSecret`. An `authwise_access_role` or
  `authwise_scope` that lists an old name must list the new one; kit's
  catalogs are moved for you, a configuration is not.

* **! The tenant's default theme (VS-D7).** A new issuer no longer gets a
  "Default" theme variant. Where no variant applies, the pages use the
  tenant's brand theme (`authwise_tenant_branding.theme_id`). A tenant
  with one look needs no `authwise_theme_variant`. What applies, in order:
  the application's variant, the audience's, the issuer's default variant,
  then the tenant's default theme. `authwise_issuer.config` no longer
  carries the starting profile's id.

FEATURES:

* **New resource: `authwise_scim_connection`** (tf#18, kit#532, train
  2026.11.5). An upstream directory (Entra ID, Okta, Google Workspace,
  OneLogin, JumpCloud) pushes a realm's users and groups through it over
  SCIM 2.0. `issuer_id` names the issuer whose host serves `base_url`
  (computed: what the directory is given). `provider_id` names the
  federated provider pushed users sign in through, with their identifier
  from `identifier_attribute` (`userName`, the default; `externalId`;
  `emails.primary`); without it the connection keeps profiles only.
  `on_delete` is `deactivate` (the default) or `delete`; `status` is
  `active` or `disabled`. A realm creates pushed users only with
  `authwise_realm_config`'s `provisioning.scim = true`, which the provider
  no longer refuses as reserved (kit 1.90.0 serves SCIM and accepts it). Data sources: `authwise_scim_connection` and
  `authwise_scim_connections`.

* **New resource: `authwise_scim_token`**. A connection's bearer token.
  kit returns it once, as `<id>_<secret>`, so `secret` is kept in state,
  marked sensitive (SCIM.md D12): protect the state as you would the
  token. There is no update: `scim_connection_id` and `expires_at` replace
  the token, and `keepers` rotates it. An imported token has no `secret`.
  Data source: `authwise_scim_tokens`.

* **`authwise_user`: `external_id`**, the directory's own id for a
  SCIM-pushed user.

* **`authwise_issuer`, `authwise_realm` and `authwise_audience`: `status`**
  (kit#972, apis v0.80.0): `active` (the default) or `disabled`, changed
  in place. A disabled issuer stops sign-in, token issue, discovery and its
  hosted pages; a disabled realm's people cannot sign in; no token is
  issued for a disabled audience. Everything under the object is kept, and
  turning it back on restores it. The administration tenant's own objects
  cannot be turned off.

* **Google reCAPTCHA as a bot check.** `authwise_realm_config`'s
  `bot_protection` takes `provider = "RECAPTCHA"` with
  `recaptcha_key_type` (`CHECKBOX` or `SCORE`, required for reCAPTCHA) and,
  for a score key, `min_score` (0 to 1; unset is 0.5). `secret_ref` names
  reCAPTCHA's legacy secret key.

* **A realm's welcome message (kit#952, train 2026.11.4).**
  `authwise_realm_config` takes `signup = { welcome_message = true }`:
  the realm then sends the `welcome` catalog message once to a person whose
  account their own action created (sign-up by form after the address is
  proven, first federated sign-in, an accepted invitation), never to one an
  administrator or SCIM creates. Off by default; a realm that never sets it
  plans no change. Whether sign-up is allowed at all stays
  `provisioning.self_signup`.

* **The provider refuses a kit older than 1.87.0, by name.** Before its
  first call to kit in a run, the provider asks kit's
  `GetInstallCapabilities` whether it lists the `identity.vocabulary`
  feature (kit#968's names). A kit that does not gets one clear error in
  place of `Unimplemented` on every renamed call: "this provider (0.35.0)
  needs kit 1.87.0 or later, which renamed clients to applications; this
  install runs kit 1.86.x", in the same words as awctl's. It asks once per run, under the
  provider's `tenant_id` (or the first tenant a request names), and a check
  it cannot make, such as one the credential is not permitted, does not
  block.

NOTES:

* **Server floors.** This release may reach an install before the servers
  its new resources need. The provider itself needs kit 1.87.0. Each
  feature below needs the server versions listed; on an older server it
  is refused by name, or guard-control answers `Unimplemented`.

  | Feature | kit | guard-control |
  | --- | --- | --- |
  | Everything (the vocabulary) | 1.87.0 | |
  | `authwise_scim_connection`, `authwise_scim_token`, `authwise_user.external_id`, `provisioning.scim` | 1.89.0 (1.90.0 for `provisioning.scim`) | |
  | reCAPTCHA in `bot_protection` | 1.89.0 | |
  | `status` on `authwise_issuer`, `authwise_realm`, `authwise_audience` | 1.91.0 | |
  | `authwise_guard_enrollment_key` | 1.87.0 | v0.30.0 |
  | `authwise_guard_node_group` and its members, grants and serving; `translated` on `authwise_guard_resource`; how a node joined | 1.87.0 | v0.31.0 |
  | `authwise_guard_trusted_issuer`, `authwise_guard_trusted_issuer_rule` | 1.89.0 | v0.32.0 |
  | `key_source_node` on `authwise_guard_trusted_issuer` | 1.89.0 | v0.32.0 |

* **apis v0.80.0** (from v0.73.0): kit v1.87.0's contract, the vocabulary
  pass (kit#968, apis v0.74.0), `RealmConfig.signup` (kit#952, apis
  v0.75.0), guard-control v0.31.1's additive contract (apis v0.76.0),
  guard-control's trusted issuers (apis v0.77.0), kit's SCIM admin API
  and reCAPTCHA (apis v0.78.0), guard-control's step-up floor comments
  (apis v0.79.0) and `status` on issuer, realm and audience (apis v0.80.0,
  train 2026.11.5).
  This release needs kit 1.87.0 or later; an older kit answers the renamed
  calls with `Unimplemented`.

* **Some resources need a newer kit than the rest, and say so.** The
  provider still works with kit 1.87.0, but these resources refuse by name,
  before calling, when kit's `GetInstallCapabilities` does not list the
  feature they need:
  * trusted issuers (`authwise_guard_trusted_issuer`,
    `authwise_guard_trusted_issuer_rule` and their data sources) need
    `guard.trusted-issuers` (kit 1.89.0), and guard-control v0.32.0;
  * SCIM (`authwise_scim_connection`, `authwise_scim_token` and their data
    sources) needs `identity.scim` (kit 1.89.0).
  * setting `status` on `authwise_issuer`, `authwise_realm` or
    `authwise_audience` needs `identity.object-status` (kit 1.91.0); an
    earlier kit would drop the field, so the write is refused instead. The
    resources otherwise work with it as before.

  As with the vocabulary check, a check the credential may not make does
  not block.

* **guard-control v0.32.0 refuses a person's unstepped writes** of
  enrollment keys, trusted issuers and their rules, and the create of an
  `authwise_guard_node` without a `public_key`, which mints an auth code
  (`PERMISSION_DENIED`, reason `STEP_UP_REQUIRED`). A service account, Terraform's usual
  credential, is exempt. With a person's `awctl auth login` sign-in these
  resources fail at apply with guard-control's own message.

* Release train 2026.11.GFK.1 (Guard for Kubernetes) and 2026.11.5. The
  Guard resources below need the guard-control versions in the server
  floors table above: enrollment keys v0.30.0, node groups and
  translated applications v0.31.0, trusted issuers v0.32.0.
* Built on tfinfra with two generator changes, released separately:
  proto3 `optional bool` fields (`authwise_guard_resource.translated`),
  and snake-case parent attributes for camelCase collections
  (`trusted_issuer_id`, not `trustedIssuer_id`). No existing resource's
  schema changes.
* A Terraform service account that manages these resources holds
  `guardcontrol.networkAdmin` (and `guardcontrol.tenantAdmin` for Guard
  grants), bound to its application (`c-…`) with `authwise_access_binding` and no
  `condition_id`. The provider docs' Guard section says so (tf#74).

FEATURES:

* **New resource: `authwise_guard_node_group`**. A named set of a Guard
  network's nodes that grants and serving refer to as one. Its members
  are `authwise_guard_node_group_members` (for nodes registered by hand),
  or the nodes that an enrollment key or trusted issuer rule naming the
  group enrolls. What the group's members may reach is
  `authwise_guard_node_group_grants`. A group serves a resource through
  `authwise_guard_resource_node_groups`. Data sources:
  `authwise_guard_node_group` and `authwise_guard_node_groups`.

* **New resource: `authwise_guard_trusted_issuer`** (train 2026.11.5).
  A token issuer registered on a network: a machine holding a short-lived
  token the issuer signed joins with it, so no secret is stored. Its keys
  come from the issuer's discovery document (`discover = true`) or an
  uploaded `jwks` (an issuer guard-control cannot reach); uploading again
  renews rotated keys. `issuer` never changes. Destroy revokes the issuer,
  and an issuer revoked out of band drops out of state. A revoked issuer
  keeps holding its `display_name` in the network, so a change that
  replaces the issuer, or registering it again after a revocation, needs
  a new `display_name`: the plan warns on a replacement that keeps it.

  A third key source, `key_source_node` (TI7, guard-control v0.32.0): a
  node of the network reads the issuer's keys where it runs and reports
  them, so an issuer guard-control cannot reach stays current with no
  upload. It is exclusive with `discover` and `jwks` here, since the
  node's reports are the keys; the issuer may start with none. A report
  that would remove every key is held: `held_key_ids` and `keys_held_at`
  are read only, adopted in the console or with awctl. Removing
  `key_source_node` needs no other source: the issuer keeps the keys last
  reported, and a held report is dropped. Against an earlier
  guard-control, a write that sets it is refused by name.

* **New resource: `authwise_guard_trusted_issuer_rule`**. Lets the holder
  of one `subject`'s token (the token's `sub`, matched exactly) join
  through an issuer, with `node_name_prefix`, `ephemeral`, `node_group`
  and `max_nodes` (unset is 100). Changing `subject` replaces the rule.
  Data sources: `authwise_guard_trusted_issuer_rule` and
  `authwise_guard_trusted_issuer_rules`.

* **New resource: `authwise_guard_enrollment_key`** (tf#74,
  guard-control#98). A secret that lets machines join a network as server
  nodes: `expiry_days` (1 to 90, unset is 30), `max_uses` (1 to 1000,
  unset is 1), `ephemeral` (refused at plan on a one-use key),
  `node_name_prefix` and `node_group`. The secret is shown once and kept
  in state. Every argument replaces the key. Refresh drops a revoked key,
  and an expired or used-up one unless `recreate_if_invalid = false`.
  Destroy revokes the key. There is no import.

* **`authwise_guard_resource`: translated applications.** `translated`
  (set on create, never changed; guard-control makes it true when a
  Kubernetes node or group serves the resource at create),
  `published_name` (the name clients use; derived when unset) and
  `virtual_address` (computed). `serving_node_groups` is read-only.

* **`authwise_guard_node`: how a node joined.** Read-only
  `enrollment_key`, `trusted_issuer_rule`, `ephemeral`, `node_groups` and
  `capabilities`. `platform` gains `PLATFORM_KUBERNETES`.

* **`authwise_guard_node_grants` and `authwise_guard_node_group_grants`
  take node group names**: a granted group means every member of it.

* **`authwise_provider`: `status`** (apis v0.68.0, kit#955): `active` or
  `disabled`. A disabled provider keeps its users and links, and sign-in
  skips it. kit refuses to disable a realm's last active provider; the
  provider does not send `force_disable`.

## 0.34.1 (November 14, 2026)

BUG FIXES:

* **A clear refusal from kit 1.87.0 and later.** kit 1.87.0 renames
  clients to applications with no aliases (kit#968), so 0.34.x would get
  `Unimplemented` on every renamed call. Before its first call to kit in a
  run, the provider now asks kit's `GetInstallCapabilities` whether it
  lists the `identity.vocabulary` feature. When it does, the provider
  stops with one error: "this provider (0.34.1) is too old for kit 1.87.0
  or later, which renamed clients to applications; this install runs kit
  1.87.x. Upgrade to provider 0.35.0 and add the moved blocks",
  with a link to 0.35.0's upgrade notes. Against kit 1.86 and earlier
  nothing changes. It asks once per run, under the provider's `tenant_id`
  (or the first tenant a request names), and a check it cannot make, such
  as one the credential is not permitted, does not block.

NOTES:

* Built from 0.34.0 with this change alone: same apis (v0.67.0), same kit
  floor (1.86.0), same schemas.

## 0.34.0 (November 12, 2026)

FEATURES:

* **New resource: `authwise_message`** (tf#75, release train 2026.11.3
  CX6). A tenant's own wording of one of kit's messages, for one `key`,
  `channel` and `locale`. Applying it publishes it, and destroying it
  resets the message to kit's built-in. It takes one shape: `texts` (the
  named parts of the built-in message) or `subject`, `html` and `text`
  (the whole mail). A message the console laid out in its layout editor
  cannot be written here. A change made in the console shows as drift.
  Import with `[tenant_id/]key/channel/locale`. If the message is
  already customised, create refuses and names the import.

* **New resource: `authwise_tenant_branding`** (tf#75, kit#953). The
  tenant's brand (`tenants/{t}/branding`): `display_name` (the brand
  name in mail and the From name), `theme_id` (the look; mail takes its
  logo and colour from it), `logo_asset_id` and `logo_dark_asset_id`.
  The resource is authoritative, and destroy clears the brand. It writes
  the same stored value as `branding` in `authwise_tenant_config`, so set
  branding in one place. It needs `identity.themes.update`.
  The provider serialises its own writes to one tenant's row
  (`authwise_tenant_config`, `authwise_tenant_branding`,
  `authwise_tenant_home_administration`). kit writes the row whole without
  a lock, so two writes from one apply could lose one of them.

BEHAVIOUR CHANGES:

* **`authwise_tenant_config` leaves `branding` alone unless `config` sets
  it** (tf#75). Before, a `config` without `branding` cleared the
  tenant's branding. Now such a config leaves branding as the tenant
  holds it, on write, on read and on destroy. It writes every other field
  by its own `config.<field>` path. A config that sets `branding`, even to
  `{}`, owns it as before. To clear branding that a config no longer
  sets, apply once with `branding = {}`.

* **`authwise_appearance_profile`: destroying the issuer's default hands
  the default to the one profile left.** kit does the same from kit#953's
  fix (apis v0.67.0). On a kit before that fix, a configuration that made
  its own profile the default could not be destroyed beside kit's own
  "Default" profile: the delete waited a minute and failed. With several
  profiles left, the choice is the configuration's, and the delete still
  waits and then refuses.

* **`authwise_issuer` leaves `startingAppearanceProfileId` out of
  `config`.** It is output only (apis v0.67.0): kit names there the
  profile it gave a new issuer of a branded tenant, and clears it once
  the configuration's first profile replaces that one. Read back into
  `config`, it made creating an issuer with `config` set fail ("inconsistent
  result after apply") and later plans show drift.
  `data.authwise_issuer_config` does not offer it.

DEPRECATIONS:

* **`branding` in `authwise_tenant_config` is deprecated** in favour of
  `authwise_tenant_branding` (kit#953), which writes the same stored
  value. Set branding in one place. kit refuses `config.branding` from
  the release train after 2026.11.3, so a configuration that still sets
  it there will fail on that kit.

NOTES:

* **Release train 2026.11.3.** Pairs with apis v0.67.0. It needs kit
  1.86.0 or later: message parts and `:apply`, the configuration mark,
  the branding singleton and its brand fields (kit#953), and the starting
  appearance profile fixes. On an earlier kit, `authwise_message` and
  `authwise_tenant_branding` fail with `UNIMPLEMENTED`; the other
  resources work as in 0.33.0.

* **kit#953 changes that reach a configuration.**
  * A new issuer of a tenant whose brand names a theme (`theme_id`) is
    given a "Default" appearance profile. The configuration's first
    profile on that issuer replaces it and becomes the default, as
    before (kit removes its own while it is untouched and unused). If
    someone has edited kit's profile, or a client or audience names it,
    it stays the default: set `is_default = true` on yours, or import
    kit's and manage it.
  * Deleting an issuer deletes its appearance profiles with it.
  * A tenant created on kit#953 or later starts with a theme "Brand",
    named in its brand's `theme_id`. `authwise_tenant_branding` owns the
    whole brand, so leaving `theme_id` out of it clears that look. So
    does an `authwise_tenant_config` whose `config` still sets `branding`
    without `themeId`. Name the theme, or import it as `authwise_theme`.
  * The brand name in mail is now `branding.display_name`, then the
    tenant's display name. An appearance profile's `display_name` is a
    label only.

* **apis v0.67.0** (from v0.63.0), kit#953. It needs a kit that serves it
  (kit 1.86.0 or later). `authwise_message` writes
  through `ApplyMessageTemplate`: one call that writes, publishes, clears
  any draft and sets the configuration mark (`managed_by`, `terraform` by
  default). `texts` are checked at plan against the parts kit lists for
  the message (`ListMessageKeys`), which differ from message to message.
  `data.authwise_tenant_config`'s `branding` gains `display_name` and
  `theme_id`. v0.64.0 removed self-service tenancy RPCs, which the
  provider does not use.

* **Built with Go 1.26.11** (CI image `go-build:20`), which fixes
  GO-2026-6859 in the standard library. `golang.org/x/net` moves to
  v0.60.0 for four HTTP/2 server advisories (GO-2026-6603, -6611, -6612,
  -6617), and the module now needs Go 1.26 to build.

## 0.33.0 (November 10, 2026)

BREAKING CHANGES:

* **! `authwise_domain`: `product` is gone; set `purpose`** (kit#942, tf#73).
  `purpose` is `issuer` (the default), `guard` or `console`, and changing a
  configured value replaces the domain. kit refuses `product`
  (`DOMAIN_PRODUCT_RETIRED`). Rename `product = "guard"` to
  `purpose = "guard"`. The state upgrades itself (schema version 3), so the
  renamed configuration plans no change. A domain that had no `product`
  reads back `purpose = "issuer"`. See "Upgrading to 0.33" on
  `authwise_domain`'s page.

NOTES:

* **apis v0.63.0** (from v0.61.0). v0.62.0 adds `Domain.purpose` and the
  console domain (kit#942), so this release needs kit 1.85.0. v0.63.0
  brings kit's WD0 wording to the descriptions generated from its comments,
  such as `authwise_provider_apple` and `authwise_factor_webauthn`. It also
  adds `PurgeAudience`, which the provider does not use.

* **Release train 2026.11.2** (devops#160). Pairs with apis v0.63.0. It
  needs kit 1.85.0 or later: domain purpose (kit#942), Guard
  administration in the administration audience (kit#940), home service
  accounts with the realm rule and the issuer refusals (kit#939), and
  guard-control 0.28.0 or later (guard-control#95) for Guard's
  administrative roles.
* **Wording (WD0).** Descriptions, error text, docs and examples say
  "create" (never "mint") and "enroll" (never "enrol"). Resource and
  attribute names, permission names and API identifiers keep their spelling
  until 2026.11.3 (`authwise_guard_enrolment_grant`,
  `guardcontrol.networks.enrol`). Two error summaries change text:
  "create service account secret failed" and "granting enrollment failed".
* **Guard administration follows identity** (kit#940, guard-control#95,
  tf#72). Guard's administrative roles (`guardcontrol.tenantAdmin`,
  `guardcontrol.networkAdmin`, `guardcontrol.viewer`) live in the tenant's
  administration audience, so the tenant needs home administration. A
  tenant's central administrators get Guard's tenant administrator role from
  kit, from their seat, with no binding. Needs guard-control 0.28.0
  and kit 1.85.0.

ENHANCEMENTS:

* **`authwise_access_binding`: a Guard administrative role in the Guard
  audience is refused at plan** (tf#72), with the reason and the tenant's
  administration audience. The audience is not rewritten. The check reads
  the tenant record, so a credential that cannot read it, such as a home
  service account, gets kit's refusal at apply instead.
* **`authwise_guard_enrolment_grant`: administrative roles land in the
  administration audience** (tf#72). guard-control writes them there and
  refuses them with FAILED_PRECONDITION and its reason when the tenant has
  no home administration. `condition_id` is the administration audience's
  step-up condition on `tenantAdmin` and `networkAdmin`.
* **`authwise_guard_enrolment_grant`: a moved grant is found again** (tf#72).
  kit moves existing administrative Guard bindings into the administration
  audience as new bindings. Read finds the grant by its subject, role and
  anchor when its binding name no longer lists, so the plan shows no change
  and `binding` takes the new name. Nothing is created twice or replaced.
  On a tenant without home administration the old grant no longer lists, so
  the plan creates it and guard-control refuses with its reason.

* **`authwise_domain`: a console address** (`purpose = "console"`, tf#73,
  kit#942). This is a hostname of the tenant's, such as `admin.acme.com`,
  where its administrators open the Authwise console. It is a custom host
  with the same records, waits and activation as the others, and its
  traffic record points at the install's edge, the same target as a sign-in
  host's. The page has an
  example.
* **`authwise_issuer_domain_binding`: a console address is refused**
  (`CONSOLE_DOMAIN_NOT_BINDABLE`), with the remedy: bind the issuer to an
  issuer host instead. `DOMAIN_NOT_BINDABLE` now speaks of `purpose`.

* **Running with a home service account** (kit#939, tf#71). The provider
  works with a service client of a tenant's own issuer, for the tenant's
  administration audience. Set `token_url` to that issuer, `audience` to the
  administration audience and `tenant_id` to the tenant. The provider's
  index page lists what such an account reaches. The tenant record, home
  administration and service accounts are out of its reach by design
  (HA-D5). It manages its own sign-in issuer's realms, and new realms that
  no issuer signs in to yet (kit 1.85.0 or later). It never
  creates or deletes an issuer, and never deletes the administration or
  Guard audience. kit refuses those with `PermissionDenied` and a stated
  reason (kit 1.85.0 or later). Verified against kit
  1.84.4-67a52d37, 1.84.4-aca155cd and 1.84.4-4907e8dd.
* **Tenancy refusals say why** (tf#71). When the tenancy service refuses
  the credential (`Unauthenticated` or `PermissionDenied`),
  `authwise_tenant_config`, `authwise_tenant_home_administration`,
  `authwise_service_account` and `authwise_service_account_secret` now
  explain it: a home service account never reaches them, so use a central
  account the owner created.

BUILD:

* **tfinfra v0.0.23** (from v0.0.22): the `keepers` description on
  `authwise_client_secret` says the successor is created. No other change.

## 0.32.0 (November 7, 2026)

NOTES:

* **Release train 2026-11.** Pairs with apis v0.61.0, kit v1.84.0,
  guard-control v0.27.0 and authwise-operator v0.45.0. It needs kit v1.84.0
  or later: tenant domains through bindings (kit#911), routed issuer paths
  (kit#876) and home administration (kit#916).

* **Breaking (!).** It removes `authwise_issuer_domain` and its activation,
  and replaces `authwise_domain.issuer_id` with `custom`; see BREAKING CHANGES.
* **apis v0.61.0.** Tenant domains through bindings (kit#911, tf#69), home
  administration (kit#916, tf#70), and guard-control's plan caps
  (guard-control#88). It needs kit with kit#911;
  see the upgrade notes on `authwise_domain`'s page. A binding or issuer
  path other than the root needs kit with kit#876 (kit develop d9a781b1 or
  later); an older kit refuses it.

BREAKING CHANGES:

* **`authwise_domain`: `issuer_id` is gone; set `custom = true`** (kit#911,
  tf#69). A domain is the tenant's and names no issuer; an issuer answers at
  a host through `authwise_issuer_domain_binding`. The state upgrades itself
  (schema version 2), and the plan shows no change to the domain. kit's
  migration already made the bindings, so import the binding rather than
  creating it: creating it again is refused with `BINDING_TAKEN`.
* **! `authwise_issuer_domain` and `authwise_issuer_domain_activation` are
  removed** (tf#69), and so are the `moved` blocks from them. This is the
  release's breaking change. Migrate in two steps:
  1. On 0.31 or earlier, move them to `authwise_domain` and
     `authwise_domain_activation` with `moved` blocks.
  2. On 0.32, replace `issuer_id` with `custom = true` on the domain, and
     import the binding kit's migration made as an
     `authwise_issuer_domain_binding`:

  ```terraform
  resource "authwise_domain" "login" {
    custom   = true
    hostname = "login.acme.com"
  }

  resource "authwise_issuer_domain_binding" "login" {
    issuer_id = authwise_issuer.main.issuer_id
    domain_id = authwise_domain.login.domain_id
  }

  import {
    to = authwise_issuer_domain_binding.login
    id = "tenants/t-01/issuers/i-01/issuer-domain-bindings/idb-01"
  }
  ```
* **Two issuers can no longer share a host's root.** kit refuses a second
  issuer at `(domain, path)` with `BINDING_TAKEN`. Before, the second row was
  stored but never served. The `authwise_issuer_config` data source and
  function examples now give each issuer its own host.

FEATURES:

* **`authwise_issuer_domain_binding`** (resource and data sources): one
  domain of the tenant at a path, where an issuer answers, each its own
  `iss`. There is no update: a change replaces it. `hostname`, `url` and
  `routable` are read back. Refusals carry their remedy: `BINDING_TAKEN`
  names the issuer already there, and `DOMAIN_NOT_BINDABLE` covers a
  product's host. Paths route since kit#876, so two issuers can share a host
  at different paths. A path's form is checked at plan, and a reserved
  first segment such as `/admin` or `/login` is refused by kit.
* **`authwise_issuer_preferred_binding`**: the binding kit mails links on
  (`Issuer.preferred_binding_id`). It replaces
  `authwise_issuer_preferred_domain`, which is deprecated; kit accepts
  `preferred_domain_id` for one more release.
* **`authwise_issuer`** gains `bindings` and `preferred_binding_id`, both
  read only. `domain_id` and `path` are optional and deprecated: on create
  they make the first binding, and afterwards they keep the values the
  issuer was created with.
* **`authwise_domain`** gains `custom`. A delete refused with `DOMAIN_IN_USE`
  names the bound issuers and says to destroy their bindings first.
  `traffic_target` is the install's edge name for a host claimed from
  kit#911 on.
* **`authwise_tenant_home_administration`** (kit#916, tf#70) turns on the
  tenant's home administration at one of its issuers, whose host then
  serves the console at `/admin/`. It calls `EnableHomeAdministration`,
  which is idempotent. There is no disable on the public service: destroy
  only drops it from state, with a warning, and an operator's
  `DisableProduct("administration")` is the only way off. The call needs
  `tenancy.administration.enable`, which only `tenancy.owner` holds, so a
  service account with `tenant.admin` is refused and the error says so.
* **`authwise_tenant_config.administration`** (read only): the tenant's
  administration entry (`issuer_id`, `audience_id`, `console_client_id`),
  null until it is enabled (tf#70).
* **`authwise_guard_network.pool_capped` and `pool_capped_at`** (read only):
  the tenant's relay-bytes cap reached (guard-control#88).
* **`authwise_guard_tenant_settings.plan`** (read only): the tenant's plan
  and its member, device and relay-bytes caps, as guard-control reads them
  from kit (guard-control#88).

BUG FIXES:

* **`path = ""` round-trips** on `authwise_issuer` and
  `authwise_issuer_domain_binding`. It used to read back as null, which
  Terraform reported as an inconsistent result after apply (tf#57).

DOCUMENTATION:

* **The issuer path.** The issuer's page, now under "Where the issuer
  answers", says that `""` (or leaving it out) is the domain's root. kit refuses `"/"` and trailing slashes rather
  than rewriting them. A non-empty path routes from kit#876 unless its
  first segment is reserved (tf#57).
* **`authwise_realm`: `authwise-strict`.** The password rules section
  describes both shipped sets. It gains an `authwise-strict` example, and the
  refusal example now lists `authwise-baseline, authwise-strict, custom`
  (kit#886, tf#60).
* **`examples/guard-catalog` is regenerated from guard-control v0.27.0
  (c9c1034).** It creates 59 permissions, and `guardcontrol.admin` carries 52 of them.
  The other seven, `networks.enrol` and `self.*`, are a person's own and stay
  off the role. The hand-kept list had fallen behind guard-control's catalog
  (gc#81's relay pools, and more), so a customer applying it got a partial
  catalog.
  * The comment above the list names the guard-control version it came from.
  * The four `guardcontrol.invites.*` permissions are gone (gc#83). From gc
    0.27.0, a Begin with an invite code is refused with `INVITE_RETIRED`.
  * The declared types `guardcontrol.tenant` and `guardcontrol.network` are
    gone, and so are kit's `access.resourceLinks.*` on the role. guard-control
    has not used them since gc#80. Re-applying over an earlier version of the
    example removes them; kit's permissions themselves stay.

## 0.31.0 (November 6, 2026)

NOTES:

* **apis v0.60.0.** Estate relay pools (guard-control#81, kit#898, tf#66),
  and `Domain.product` (kit#903, tf#67). Like 0.30.0, it needs
  guard-control v0.26.0 or later.
  * Pairs with guard-control v0.26.0 and kit v1.83.0.
  * A custom Guard address needs kit v1.83.0 or later (kit#903). An older kit
    ignores `product` and creates a native host. The apply then fails with
    an inconsistent result, and the stray host must be deleted by hand.
    Upgrade kit first.
  * The invite removal below is the release's one breaking change.
* **Not modelled.** The operator's incident actions are not modelled:
  `:killPool` and `:restorePool` on a network, and `:revokeCredential`.
  They belong to awctl or the console.

FEATURES:

* **`authwise_guard_relay_pool`.** A named set of relays at the estate's
  root (`relay-pools/rp-…`), shared across tenants' networks. Operators
  only: guard-control refuses a tenant's credential.
  * `select` orders the pool's relays for a node: `served-order` (the
    default) or `nearest` (by the node's `region`).
  * `default` makes it the **estate** default: every tenant may use it,
    and it is the default for a tenant without one of its own.
  * guard-control refuses to delete a pool in use (`RELAY_POOL_IN_USE`).
    Take it off networks and out of tenants' access first.
* **`authwise_guard_pool_relay`.** A relay of a pool (`pool-relays/rl-…`).
  Changing `pool` moves it in place.
* **`authwise_guard_relay_credential`.** A relay's `grk_…` credential, for
  a pool relay or a network's own relay (`:issueCredential`).
  * It is issued once on create and kept in state, sensitive.
  * Changing `rotation` replaces the resource and issues a new credential.
  * Destroy revokes nothing; revoking is an operator's action outside
    Terraform. A credential guard-control no longer holds drops from
    state at refresh, and the next apply issues a new one.
  * There is no import, since importing would have to issue.
* **`authwise_guard_relay_pool_access`.** Which pools a tenant may use
  beyond the estate default, and its **tenant** default pool
  (`default_pool`). Operators only, one per tenant, and authoritative.
  Destroy writes it empty.
* **`authwise_guard_network.relay_pool` and `pool_fallback`.**
  * `relay_pool` takes the pool's name (`relay-pools/rp-…`), e.g.
    `authwise_guard_relay_pool.<name>.name`. guard-control refuses a slug.
    Unset on create, the network takes the tenant's default pool.
  * `pool_fallback` serves the pool after the network's own relays.
  * `pool_killed` and `pool_killed_at` are read-only.
* **`authwise_guard_node.region`** orders a `nearest` pool's relays for the
  node.
* **`authwise_guard_relay`** reads back `has_credential`, `last_report_at`
  and `reported_version`.
* **Data sources.** `authwise_guard_relay_pool(s)` and
  `authwise_guard_pool_relay(s)` are the operator's views.
  `authwise_guard_allowed_relay_pools` is the tenant's: the pools its
  networks may use.
* **Example.** `examples/guard-relay-pools`: an operator's pools, a pool
  relay and its credential, a tenant's access, and a network on a pool.
* **`authwise_domain.product` (tf#67, kit#903).** A custom Guard address,
  such as `guard.acme.com`, that the tenant's people type into the Guard
  client in place of `<slug>.guard.<estate>`.
  * `product = "guard"` is the only value, and it conflicts with
    `issuer_id`. Changing it replaces the domain.
  * It has an issuer host's lifecycle: `dns_records`, the waits, and
    `authwise_domain_activation` unchanged.
  * Its `traffic` record points at the tenant's default Guard address, so
    the tenant needs a slug first, set on the tenant in kit.
    `traffic_target` is empty on it.
  * kit gates it by plan (`PLAN_REQUIRED`). A trial has the default address
    only.
  * The `authwise_domain(s)` data sources read `product` back.

BREAKING CHANGES:

* **`authwise_guard_invite` and the `authwise_guard_invite(s)` data sources
  are removed (tf#67, kit#902 D5).** Guard's Invite entity is retired.
  * To invite a person, use kit's invitation (the console's "Invite a
    person"). Grant them a network with `authwise_guard_enrolment_grant`.
    They join by typing the tenant's Guard address into the client and
    signing in.
  * Remove `authwise_guard_invite` from configuration, and from state with
    `terraform state rm` or a `removed` block. Its invites stay at
    guard-control until guard-control retires them (guard-control#83).

## 0.30.0 (November 6, 2026)

NOTES:

* **apis v0.57.0.** Guard's tenant collapse (guard-control#80, kit#899).
  It needs guard-control v0.26.0 or later, the release that implements
  it. Against an earlier guard-control, the Guard resources here do not
  work. Upgrade the provider and guard-control together.
* **Pin before upgrading.** A root pinned `~> 0.29` allows 0.30.0, and
  takes it on `terraform init -upgrade`. A root whose guard-control is
  still before the cutover should pin `~> 0.29.0`, which allows only
  0.29 patch releases, until guard-control is upgraded.

FEATURES:

* **`authwise_guard_tenant_settings` (tf#65).** Guard's settings for a kit
  tenant, keyed by the kit tenant's id (`t-…`):
  * writable: `labels`, `config.users.realms` and
    `config.deprovisioning.enabled`;
  * read-only: `slug`, `display_name`, `status`, `issuer`, `audience` and
    `console_client_id`.
  * The slug is the kit tenant's slug. Set it on the tenant in kit, with
    `awtenant tenants update --slug` (kit 1.83.0 or later). guard-control
    refuses to write it (`SLUG_MANAGED_BY_IDENTITY`).
  * Create and update both write with guard-control's `PatchTenant`, and
    send only what the plan changes. An attribute left unset is not
    written.
  * guard-control refuses a tenant kit has not turned Guard on for
    (`GUARD_NOT_ENABLED`) or one that is suspended (`TENANT_SUSPENDED`).
    The provider shows guard-control's message.
  * **Destroy writes nothing.** It removes the resource from state and
    leaves the settings on the tenant.
* **`authwise_guard_node.platform`** (apis v0.55.0): the platform the
  node enrolled from. Read-only.

BREAKING CHANGES:

* **There is no Guard tenant (tf#65).** Guard is keyed by the kit tenant.
  * `authwise_guard_tenant` and `authwise_guard_tenants` are removed, with
    every users-link and parent attribute. Use
    `authwise_guard_tenant_settings` for Guard's settings on a tenant.
  * Every Guard resource and data source takes the kit tenant's id
    (`t-…`) as `tenant_id`. A Guard tenant's id (`gt-…`) fails at plan,
    with the upgrade steps.
  * `authwise_guard_enrolment_grant` binds in kit at the kit tenant. Its
    import ID is `<t-id>/<binding>`.
* **`authwise_guard_deprovisioning` (resource and data source) is removed
  (tf#65).** guard-control sweeps with its install's own credential, so a
  tenant has no account to give it. Turn the sweep on with
  `authwise_guard_tenant_settings`, `config.deprovisioning.enabled = true`.
  Remove it from configuration, and from state with `terraform state rm`.
* **Action needed: state written before 0.30.0.** The provider does not
  rewrite state. A Guard resource whose state still holds a `gt-…` id
  fails at plan, before guard-control is asked, so nothing is dropped or
  recreated. For each one:
  1. Set `tenant_id` to the kit tenant's id.
  2. Move the resource across: `terraform state rm <address>`, then
     `terraform import <address> tenants/t-…/networks/n-…` (or `removed`
     and `import` blocks), using the name guard-control now reports for
     it.
  3. Remove `authwise_guard_tenant` and `authwise_guard_deprovisioning`
     from configuration and state.

## 0.29.0 (November 4, 2026)

NOTES:

* **tfinfra v0.0.22.** It adds `ConfigDataSource.Omit`, used below, and
  changes nothing else in the generated code.
* **apis v0.54.0.** `cimd.allow_any_host` and the fail-closed rule need a
  kit carrying kit#413's fail-closed change (develop bf296832). An older
  kit ignores `allow_any_host` and still reads an empty
  `trusted_domains` with `enabled` as any host.

FEATURES:

* **CIMD fails closed: `issuer_config.cimd.allow_any_host` (kit#413,
  tf#64).** An issuer with `cimd.enabled` must now either name its
  hosts in `trusted_domains` or set `allow_any_host = true`, the
  deliberate setting that accepts a document from any https host.
  * kit refuses neither and refuses both, at apply, and the provider
    shows kit's message.
  * kit judges the issuer the write leaves, so switching between the
    two settings is one apply.
  * `allow_any_host` works in both the data source and
    `provider::authwise::issuer_config`. It is sent only when set, and
    nothing is checked at plan.
  * **Action needed:** a configuration that enables CIMD with no
    `trusted_domains`, which 0.28.0 documented as any host, is refused
    once kit carries the rule. Add `allow_any_host = true` to keep that
    behaviour, or list the hosts.

BREAKING CHANGES:

* **`data.authwise_interactive_client_config` no longer takes
  `metadata_document` (tf#63).** kit writes it on the clients it derives
  from a Client ID Metadata Document, and a value set on any other client
  never had an effect. A configuration that sets it now fails at plan
  with an unsupported-argument error: remove the attribute.

## 0.28.0 (November 4, 2026)

NOTES:

* **apis v0.53.0.** `cimd` needs a kit carrying kit#413, expected in
  kit v1.78.0. An older kit ignores it.

FEATURES:

* **Client ID Metadata Documents (kit#413, tf#62).** `issuer_config.cimd`
  lets an issuer accept an https URL as a `client_id`. kit fetches the
  client's registration from the document at that URL, as MCP clients
  such as Claude do. It works in both the data source and
  `provider::authwise::issuer_config`.
  * `enabled` defaults to false.
  * `trusted_domains` lists the hosts whose documents are accepted,
    matched exactly against the URL's host. Empty with `enabled = true`
    accepts any https host.
  * An issuer that never set `cimd` plans no change. Nothing is checked
    at plan beyond types.
  * The issuer_config pages gain an example: an issuer accepting
    Claude's documents from `claude.ai`.

ENHANCEMENTS:

* **`interactive_client_config.metadata_document`, from apis v0.53.0.**
  kit writes it on clients it derives from a Client ID Metadata Document,
  and a value set on any other client changes nothing. It is generated
  as an input only because the config builder exposes every field.

## 0.27.0 (November 4, 2026)

NOTES:

* **apis v0.52.0.** `access_token_claim_scopes` needs a kit carrying
  kit#892, which is on kit develop and not yet tagged. An older kit
  ignores it.

FEATURES:

* **Profile claims in access tokens (kit#892, tf#61).**
  `audience_config.access_token_claim_scopes` lists the OpenID Connect
  scopes whose claims kit also writes into the audience's access tokens,
  so an API that validates the bearer can see who called without a
  userinfo round trip. It works in both the data source and
  `provider::authwise::audience_config`.
  * Any of `profile`, `email` and `phone`, each at most once.
  * The default is empty, and an audience that never set it plans no
    change.
  * kit refuses any other value, or a repeat, at apply. The provider
    shows kit's message as is.
  * A claim is copied only when the grant includes its scope.
  * The audience_config pages gain an example: an API that wants the
    caller's name and email in the bearer.

## 0.26.0 (November 3, 2026)

NOTES:

* **apis v0.51.0, kit v1.75.0.** An older kit ignores
  `password_rule_set`.

FEATURES:

* **Password rule sets (kit#890, tf#59).**
  `realm_config.provisioning.password_rule_set` names the catalog set of
  password rules a realm follows:
  * Unset or empty means `authwise-baseline`. A realm that never set it
    plans no change.
  * `custom` means kit's built-in floor plus `password_validators`
    alone.
  * Any other value must be a set the kit build ships. kit refuses
    anything else at apply, and the provider shows kit's message
    unchanged. The name is not checked at plan.
  * `password_validators` are documented as extras on top of the set:
    they can only tighten it, and the strongest rule of each type wins.
    The `authwise_realm` page gains a "Password rules" section with
    examples.

## 0.25.0 (November 2, 2026)

NOTES:

* **apis v0.50.0, kit v1.73.0.** kit v1.73.0 applies the three new
  fields (kit#879, kit#880, kit#881). An older kit ignores them.

FEATURES:

* **Returning-user continuity (kit#878, tf#58).**
  * `issuer_config.remember_identifiers` lets the login page offer
    "Continue as b***@acme.com" after the session has ended. It has three
    states: unset is on for an identifier-first issuer and off
    otherwise, and the provider leaves it unset unless you set it. An
    existing issuer therefore plans no change.
  * `issuer_config.persistent_session` keeps the session cookie across
    a browser restart, for the session's remaining absolute lifetime.
    The default is false.
  * `authwise_realm_authentication_policy.session.idle` ends a session
    left untouched for that long. kit requires it, at most `168h`, when
    `absolute` exceeds `12h`. `absolute` may go up to `720h` with a
    `NONE` floor and `12h` with a factor floor. kit refuses anything else
    at apply.
  * The two issuer fields work in both the data source and
    `provider::authwise::issuer_config`.

## 0.24.0 (November 1, 2026)

NOTES:

* **apis v0.48.0, kit v1.70.0.** `identifier_hint` and
  `requested_authn_context` need kit v1.70.0 (kit#865). An older kit
  drops them. The functions below need Terraform 1.8 or later. The rest
  of the provider still runs on older versions.

FEATURES:

* **`authwise_provider_saml`: `identifier_hint` and
  `requested_authn_context` (kit#865).**
  * `identifier_hint` controls how the identifier that routed a person
    to the partner reaches it. It is one of three values, checked at plan:
    * `LOGIN_HINT_QUERY` (the default): a `login_hint` query parameter
      on the SSO URL, as Entra ID, Google Workspace and Okta document.
    * `SUBJECT`: a `<saml:Subject>` in the AuthnRequest. Entra ID refuses
      it with AADSTS900236.
    * `NONE`: nothing is sent.
  * `requested_authn_context` (`comparison`, `class_refs`) sets the
    RequestedAuthnContext kit sends. Unset requests nothing, which Entra
    ID needs for passwordless and MFA users (AADSTS75011). kit refuses a
    `comparison` other than `exact`, `minimum`, `better` or `maximum`,
    and refuses an empty or blank `class_refs`. Both refusals happen at
    apply.
  * The Registry page now gives the two forms `identifier_source` takes:
    `assertion.name_id` (the default) and `assertion.attributes.<name>`.

* **Config data sources as provider-defined functions (#55).**
  `provider::authwise::issuer_config`, `realm_config`, `audience_config`,
  `tenant_config` and `endpoint_auth` each take one object, written with
  the matching data source's arguments. They return the same string the
  data source exposes as `json`, and apply the same checks: attribute
  names, types, enum values, durations, oneofs and reserved fields.
  Terraform reads a data source at apply whenever a resource named in
  its arguments has a change planned. A function is evaluated at plan,
  so `authwise_issuer.config = provider::authwise::issuer_config({...})`
  no longer plans a no-op issuer update every time a provider or realm
  it names changes. `examples/identifier-first` now uses it, and the data
  source pages point to it.

ENHANCEMENTS:

* **Guard, from apis v0.48.0:**
  * `authwise_guard_node.slug` is the node's DNS label. You can set it,
    or the server derives it from `display_name`.
  * `authwise_guard_network.mesh_domain` is read-only.
  * `authwise_guard_resource.addresses` is read-only: what each serving
    node last resolved an application to.

## 0.23.0 (October 31, 2026)

NOTES:

* **tfinfra v0.0.21; apis v0.45.0, kit v1.67.0.** No new kit is needed.
  Every value this release refuses at plan was already refused by kit or
  failing against it.
* **Config data source pages say what each attribute is (#53).** Every
  input of the `provider_*`, `factor_*`, `saml_relying_party_config` and
  `interactive_client_config` data sources, nested ones included, takes
  its description from the apis proto comment (tfinfra v0.0.21). Where
  a comment is internal or wrong for an input, the provider replaces it.
* **Why an issuer plans a no-op update when a provider changes (#55).**
  If a resource named in a config data source's arguments has a change
  planned, Terraform reads the data source at apply, even though every
  argument is known. The `json` output is then unknown, and the resource
  that takes it plans an update that applies as a no-op. This is
  Terraform's behaviour, not the provider's. The pages of
  `authwise_issuer_config`, `authwise_realm_config`,
  `authwise_audience_config`, `authwise_tenant_config` and
  `authwise_endpoint_auth` now say so, and name `jsonencode` as the way
  to keep those plans quiet.

BUG FIXES:

* **`authwise_provider_saml.idp_sso_binding` and
  `authwise_saml_relying_party_config.acs_binding` take the SAML binding
  URN (#53).** Both were unchecked strings. kit takes
  `urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect` or
  `…:HTTP-POST`, and a provider written with the short name
  `HTTP-Redirect` applied cleanly and then broke every sign-in at
  `/authorize`. The plan now refuses anything else, naming the URNs. The
  short names `HTTP-Redirect` and `HTTP-POST` are still accepted and are
  encoded as the URN, so a config written that way now works. The first
  plan after upgrading updates a provider created with the short name.
* **`authwise_realm_config` refuses kit's reserved provisioning fields at
  plan (#54).** No kit build acts on `admin_direct`, `scim`,
  `admin_set_permanent_password` or `allowed_provider_types`, so kit
  refuses a realm write that sets one (true, or a non-empty list) at
  apply. The plan now refuses it first with kit's reason, and each
  field's description says it is not yet supported. Setting one to
  false or empty is still accepted.

## 0.22.0 (October 28, 2026)

NOTES:

* **Paired with [apis v0.45.0](https://git.authwise.com/authwise/apis/-/releases/v0.45.0)
  and kit v1.67.0.** An older kit does not have `preferred_domain_id`:
  it ignores the write, so `authwise_issuer_preferred_domain` is found
  gone at every refresh and planned again, and mailed links stay on the
  native host.

FEATURES:

* **New resource `authwise_issuer_preferred_domain` (#52, kit#857).**
  It sets the host kit builds the links it mails on: an invitation's
  accept, a password reset, an address verification. Point it at the
  custom domain your applications sign in on, and an invitation's
  one-button accept leaves the person signed in where the application
  looks, instead of on the native host. It takes the issuer's native
  domain or a custom domain attached to it; kit refuses any other, and
  keeps links on the native host until the custom domain is `ACTIVE`.
  It is its own resource because a custom domain names its issuer, so
  the issuer naming the domain back would be a cycle. Destroying it sets
  the issuer back to its native host; releasing the domain does too, on
  kit's side, and the next refresh finds the resource gone.
* **`authwise_issuer` and its data sources read back
  `preferred_domain_id`.** It is output only. An update of the issuer
  plans it as known after apply, since the resource above may change it
  in the same apply.

## 0.21.1 (October 26, 2026)

NOTES:

* **Worked branding examples (#50, docs#24).** `authwise_theme` and
  `authwise_appearance_profile` have examples on their pages, and
  `examples/branding` applies them whole: a logo asset, a theme built
  from the center layout's starter, a default appearance profile and a
  second one a client signs in with. The theme's description says the
  layout is fixed at creation, that colours are six hex digits without
  `#`, and that `content` names an asset at `/assets` plus its `path`.
  No provider behaviour changes.

## 0.21.0 (October 26, 2026)

NOTES:

* **Paired with [apis v0.43.0](https://git.authwise.com/authwise/apis/-/releases/v0.43.0)
  and kit v1.61.0.** kit fills `account_client_id` and honours
  `request_limits` from v1.61.0. An older kit never fills
  `account_client_id`, so it stays null, and ignores `request_limits`,
  keeping its defaults.

FEATURES:

* **`authwise_issuer` and its data sources read back `account_client_id`
  (#34, kit#827).** This is the issuer's "Account Security" client,
  which kit creates at the issuer's first audience; it is output only and
  lives outside `config`, so an issuer that sets `config` does not drift.
  In the apply that creates the first audience the resource still reads
  it as null; read the `authwise_issuer` data source with `depends_on` on
  the audience to use it in that apply, as the issuer page shows.
  `config.account_client_id` remains an override that wins when set.
* **`authwise_provider_magic_link` takes `request_limits` (#49,
  kit#831).** It caps sign-in requests per hour: `per_identifier_per_hour`
  (1 to 20, default 3), `per_ip_per_hour` (1 to 100, default 10) and
  `per_realm_per_hour` (1 to 10000, default 500). Each field is set
  alone; 0 or unset takes kit's default, and there is no unlimited. A
  higher cap lets more mail through, to a person's inbox or to someone
  probing addresses. kit refuses a value out of bounds at apply; the
  provider has no plan-time range check, as with `code_length`.

## 0.20.0 (October 26, 2026)

NOTES:

* **Paired with [apis v0.41.0](https://git.authwise.com/authwise/apis/-/releases/v0.41.0).**
  The two new attributes take effect from kit v1.59.0. An older kit ignores
  them and keeps its defaults, so this release is safe ahead of the kit
  upgrade.
* **A realm people are invited into should set
  `provisioning = { invitations = true }` (kit#816).** A realm created
  through the API has invitations off until its config turns them on.
  From kit v1.59.1 an invite to such a realm is refused at send. The
  passwordless example and the `authwise_provider_magic_link` example now
  set it.

FEATURES:

* **`authwise_provider_magic_link` takes `link_scope` and
  `unknown_address` (#48, kit#817, kit#825).** Leaving them unset keeps
  kit's defaults, and each alternative gives something up.
  `link_scope = "ANY_BROWSER"` lets the link sign in whichever browser
  opens it, once the person confirms. Whoever reads the mailbox can then
  sign in anywhere, so pair it with a step-up rule. It applies only with
  `LINK_AND_CODE`; the default is `SAME_BROWSER`.
  `unknown_address = "TELL"` tells a person their address has no
  account, where the realm would not create one. That reveals which
  addresses have accounts, at the rate the request throttle allows. The
  default is `SILENT`. Both take kit's upper-case spelling, as `mode`
  does.

## 0.19.0 (October 26, 2026)

NOTES:

* **Paired with [kit v1.56.0](https://gitlab.authwise.io/authwise/kit/-/releases/v1.56.0) and [apis v0.40.0](https://git.authwise.com/authwise/apis/-/releases/v0.40.0); kit v1.56.0 or later is required.** kit merged issuer
  domains into domains (kit#808): every domain now has an id (`d-…`), an
  issuer names its host by that id, and a custom host is a domain with an
  issuer. Upgrade kit first. Keep a copy of the state before the first
  apply with 0.19.0 (`terraform state pull`): 0.18 cannot read the state
  0.19.0 writes. The `authwise_domain` page has the upgrade steps.
* **The upgrade was run against a real kit.** 0.18.1 state (a domain, an
  issuer on it, an audience) on kit v1.55.0, kit rolled to v1.56.0, then
  0.19.0 with the recipe's configuration: the plan was empty before and
  after apply. A custom host's waits were tested against the provider's
  fakes only, as that install had no domain controller.

BREAKING CHANGES:

* **`authwise_domain.domain_id` is the domain's id, assigned by Authwise;
  the hostname moves to `hostname` (#47).** Replace `domain_id = "<host>"`
  with `hostname = "<host>"`. Existing state upgrades itself: the refresh
  finds each domain by its hostname and records its id, and the plan
  shows no changes. `config` is removed (it had no settings). Import takes
  `tenants/{t}/domains/{d}`, or the hostname in place of the id.
* **`authwise_issuer.domain_id` replaces `domain_name` as the issuer's
  host (#47).** Set `domain_id = authwise_domain.<name>.domain_id`;
  `domain_name` is now read-only and holds the hostname. Kit fills in the
  id for existing issuers, so the plan shows no changes. If it plans to
  replace an issuer, do not apply: kit is older than v1.56.0.

FEATURES:

* **`authwise_domain` takes a custom host (#47).** With `issuer_id` set it
  is a hostname of yours serving that issuer, with everything
  `authwise_issuer_domain` had: `dns_records`, `state`, the `failure_*`
  attributes, `traffic_target`, `certificate_expires_at`, the wait for the
  DNS records on create and for the hostname's release on destroy, and
  timeouts. It adds `activated_at` and `labels`.
* **New resource `authwise_domain_activation` (#47):**
  `authwise_issuer_domain_activation` for an `authwise_domain`. It takes
  the domain's `name` in `domain`, waits for `PROVISIONING` or `ACTIVE` in
  the same way, and refuses a native host, which has nothing to wait for.

DEPRECATIONS:

* **`authwise_issuer_domain` and `authwise_issuer_domain_activation` (#47).**
  They still work, through kit's deprecated issuer-domains API, and go
  once kit removes it (kit#810). Move with `moved` blocks to
  `authwise_domain` and `authwise_domain_activation` (Terraform 1.8 or
  later): the domain keeps its id and certificate, and the plan shows no
  changes. On older Terraform, `terraform state rm` and import by the same
  id.

## 0.18.1 (October 23, 2026)

NOTES:

* **apis v0.39.0, kit v1.53.1, unchanged from 0.18.0.**

BUG FIXES:

* **`authwise_issuer_domain_activation` no longer waits forever (#46).**
  0.18.0 waited for `ACTIVE`, but a domain reaches `ACTIVE` only once
  Authwise finds the traffic record in public DNS, and that record waits
  on the activation, so the apply timed out. Create now returns at
  `PROVISIONING` or `ACTIVE`: from `PROVISIONING` the certificate is
  issued and attached and the hostname routes, so the traffic record can
  go in with no window of TLS errors. `state` says which it saw; `ACTIVE`
  follows on the controller's next check once the traffic record has
  propagated. A `FAILED` domain still fails the apply, and the timeouts
  are unchanged. An apply that timed out under 0.18.0 saved no
  activation; run it again with 0.18.1.

## 0.18.0 (October 23, 2026)

NOTES:

* **apis v0.39.0, kit v1.53.1, unchanged from 0.17.1.** The new resource
  needs nothing new on the server.

BREAKING CHANGES:

* **`authwise_issuer_domain` drops `wait_for_active`.** It could not finish
  in the apply that creates the challenge record, which needs the domain
  first. Remove it from the configuration and use
  `authwise_issuer_domain_activation` (below). State written by 0.17 needs
  nothing.

FEATURES:

* **New resource `authwise_issuer_domain_activation`:** waits until an
  issuer domain is `ACTIVE`. Put it between the challenge record
  (`depends_on`) and the traffic record (which depends on it), and one
  apply creates the domain and the challenge record, waits for the
  certificate, then points traffic, with no window of TLS errors. It owns
  nothing in Authwise; destroying it only forgets it.

## 0.17.1 (October 22, 2026)

NOTES:

* **kit v1.53.1; apis v0.39.0 unchanged.** The two refusals below come
  from kit v1.53.1; against v1.53.0 nothing changes.
* The `authwise_issuer_domain` doc says how a destroy orders a domain
  before its issuer, which kit v1.53.1 requires (`ISSUER_HAS_DOMAINS`,
  kit#796).

BUG FIXES:

* **`authwise_issuer_domain` names the `DOMAINS_UNAVAILABLE` refusal:** an
  install with no domain controller refuses create (kit#798), and the
  diagnostic now says why. `PLAN_REQUIRED` names the plan as "Business"
  rather than kit's enum spelling.
* **`authwise_issuer` names the `ISSUER_HAS_DOMAINS` refusal:** kit
  refuses to delete an issuer that still has custom domains (kit#796), and
  the destroy diagnostic now names the count and a hostname and says to
  destroy the domains first.

## 0.17.0 (October 21, 2026)

NOTES:

* **apis v0.39.0, kit v1.53.0.** `authwise_issuer_domain` needs kit
  v1.53.0 or later; the other resources need nothing new.

FEATURES:

* **New resource `authwise_issuer_domain` (#44):** a hostname of yours,
  such as `login.acme.com`, that serves an issuer, with the certificate
  obtained and renewed by Authwise. Create returns once the computed
  `dns_records` (one `traffic` and one `challenge` record) are known, so
  DNS resources keyed on `purpose` take them in the same apply.
  `wait_for_active` waits for the certificate; destroy waits until the
  hostname is released. `traffic_target`, `state`, `failure_code`,
  `failure_message`, `failure_record` and `certificate_expires_at` read
  back. Create's
  refusals name their reason (`HOSTNAME_CLAIMED`, `HOSTNAME_APEX`,
  `HOSTNAME_IS_ISSUER`, `PLAN_REQUIRED`). Needs kit v1.53.0.

## 0.16.3 (October 20, 2026)

NOTES:

* **tfinfra v0.0.20; apis v0.34.0, guard-control v0.17.0, kit v1.47.0.**
  No new server requirement. Parent identifiers
  (`tenant_id`, `realm_id`, `issuer_id`, `audience_id`, `network_id`, …)
  now read back from the resource's name, and are filled into existing
  state on the next refresh. A parent the configuration omits shows the
  provider default instead of null. Removing a configured parent from the
  configuration, or changing the provider default, keeps the resource where
  it is rather than replacing it. Workspaces that worked around #43 with
  `lifecycle { ignore_changes = [tenant_id] }` (or `[realm_id]`) can drop
  the block.

BUG FIXES:

* **An import no longer forces replacement (#43):** importing a resource
  whose configuration sets its parent, such as `authwise_guard_network`
  with `tenant_id` or `authwise_factor` with `realm_id`, left the parent
  null in state. The first plan then replaced the resource
  (`+ tenant_id = "gt-…" # forces replacement`). The parents now land in
  state on import and on every read, and the plan after an import is
  empty. Changing a configured parent still replaces the resource
  (tfinfra v0.0.20).

## 0.16.2 (October 18, 2026)

NOTES:

* **tfinfra v0.0.19; apis v0.34.0, guard-control v0.17.0, kit v1.47.0.**
  No new server requirement. State written by 0.16.0 or earlier shows the
  whitespace diff below once more. Applying it sends nothing to the
  server, because the update mask leaves out a config that compares equal,
  and the next plan is clean.

BUG FIXES:

* **Whitespace-only diffs on `config` after upgrading:** the config data
  sources' `any` (and every Any- or Struct-typed attribute read from the
  server) came from protojson, which varies its whitespace on purpose,
  seeded from a hash of the provider binary. Each build could spell the
  same value differently: 0.14.0 to 0.16.0 put a space after the commas,
  and 0.16.1 did not. Terraform compares the configured string with state
  as written, so `config = data.authwise_*_config.x.any` planned
  `jsonencode( # whitespace changes )` after an upgrade. The encoding is
  now compact in every build (tfinfra v0.0.19).
* **A list or map written empty reads back empty:** `labels = {}` or an
  empty list was read back as null (tfinfra v0.0.17).

## 0.16.1 (October 18, 2026)

NOTES:

* **apis v0.34.0, guard-control v0.17.0, kit v1.47.0.** No new server
  requirement: the same releases as 0.16.0.

BUG FIXES:

* **`authwise_secret` plans without the material when it isn't sent:** a
  null `payload_wo` with `payload_wo_version` set failed every plan with
  "payload_wo_version without payload_wo", even when the plan would send
  nothing. A workspace that fed `payload_wo` from an ephemeral variable,
  set only to create or rotate, could not plan without the secret on disk.
  The check now runs at plan against state: `payload_wo` is required only
  when creating an inline secret or when `payload_wo_version` changes, and
  may be null otherwise.

## 0.16.0 (October 14, 2026)

NOTES:

* **apis v0.34.0, guard-control v0.17.0, kit v1.47.0.** A role other than
  `guardcontrol.user`, a grant at a network, and a lookup by slug need
  guard-control v0.17.0 (guard-control#57, #59). Against an older
  guard-control, these fail with Unimplemented. A central administrator's
  credential writes role grants with its own bearer. A users-link home
  administrator's credential is written as the tenant's product principal,
  which needs a kit release carrying kit#776 (none yet; v1.47.0 does not).
  Existing enrolment grants keep the enrolment calls and need nothing
  newer: their state gains `role = "guardcontrol.user"` on refresh,
  without replacing them. The rest of the provider still works with
  guard-control v0.16.0 and kit v1.46.0.

FEATURES:

* **`authwise_guard_enrolment_grant` gains `role` and `network_id` (#42):**
  `role` is `guardcontrol.user` (the default: may enrol),
  `guardcontrol.tenantAdmin`, `guardcontrol.networkAdmin` or
  `guardcontrol.viewer`, and is written through guard-control's `GrantRole`.
  A role is bound at the Guard tenant, or at the network `network_id`
  names. `networkAdmin` requires a network and `tenantAdmin` refuses one;
  both are checked at plan. The administrative roles carry the home's
  step-up condition, which is reported as `condition_id`. Import still
  takes `<gt-id>/<binding>`, and the role and network are read back.
* **`authwise_guard_tenant` by `slug` (#42):** the data source takes `slug`
  or `name`, exactly one. A slug is resolved through guard-control's
  unauthenticated `ResolveTenant`, then the tenant is read by name as
  before, so configurations need not hard-code a `gt-…`. The slug is only an
  alias: pass `guard_tenant_id` to other resources.
* **apis v0.34.0 fields:** Guard tenants report `slug`, `product_client_id`,
  and `users.administers`, `users.console_client_id` and
  `users.step_up_condition_id`. `authwise_guard_network` takes an optional
  `slug`.

## 0.15.0 (October 14, 2026)

NOTES:

* **apis v0.33.0, guard-control v0.16.0, kit v1.46.0.** The two new Guard
  resources and the data source need guard-control v0.16.0; against an older
  guard-control every call fails Unimplemented. An enrolment grant is
  written on the users-link home with the provider's own bearer, which
  must administer the users-link tenant: a tenant administrator's
  credential is admitted by a home on kit v1.46.0 or later (kit#770). On
  an older home, apply with an operator credential or one holding
  `access.bindingAdmin` at the tenant. The deprovisioning account needs a
  guard-control install with `sweep.sealKeyFile` in remote access mode.
  The rest of the provider still works with kit v1.45.0 and guard-control
  v0.15.0.

FEATURES:

* **`authwise_guard_enrolment_grant` resource (#41):** lets one user or
  group of a Guard tenant's users-link tenant enrol devices: a
  `guardcontrol.user` binding at the Guard tenant, written through
  guard-control's `GrantEnrolment`, which fixes the role and the resource.
  Every argument replaces the grant, and destroying it revokes the
  binding. It is the same row an `authwise_access_binding` with that role
  writes, so declare a grant one way only. Import by
  `<gt-id>/<binding>`; a grant anchored at a network is refused.
* **`authwise_guard_deprovisioning` resource and data source (#41):** the
  service account the deprovisioning sweep re-checks the users-link home
  with. `client_secret_wo` is write-only, as `authwise_secret.payload_wo` is:
  sent on every change and bumped with `client_secret_wo_version`, never
  stored. guard-control tests the credential before storing it, and
  destroying the resource clears it. The data source reads the last
  sweep's result (`last_result`, `last_message`, `last_revoked`). Import by
  `gt-…`.

IMPROVEMENTS:

* Guard resources now run their own config validation; the wrapper that
  refuses a Guard resource without `guard_endpoint` used to hide it.

## 0.14.0 (October 14, 2026)

NOTES:

* **apis v0.31.0, api-client-support v0.4.1, kit v1.45.0, guard-control
  v0.15.0.** `authwise_tenant_config` needs kit v1.45.0, the first kit
  release in which `tenant.admin` carries `tenancy.tenants.update` (kit#769).
  On an estate that was already running, the `tenant.admin` role at central
  also needs that permission written to it in Access. Without it, under
  client-credentials auth, every write the resource makes is refused with
  PermissionDenied. The data source makes no API call. The rest of the
  provider still works with kit v1.43.0.

FEATURES:

* **`authwise_tenant_config` resource and data source (#40):** manage an
  existing tenant's `TenantConfig` (its brand, `branding.logo_asset_id` and
  `branding.logo_dark_asset_id`, and the tenant-level token lifetimes and
  CORS) and optionally its `labels` through `PatchTenant`, with a mask over
  only those. The tenant's display name, owner and classification are left
  alone, and the resource never creates or deletes a tenant. `config` is
  authoritative. Destroy clears the config, and `labels` when set, so the
  logo assets can be deleted after it: name the logo as
  `authwise_asset_content.x.asset_id`, since kit refuses deleting an asset,
  or removing its content, while the brand names it. The data source
  builds the config from typed attributes, as `authwise_issuer_config`
  does. Import by `t-…` or `tenants/t-…`.

## 0.13.1 (October 14, 2026)

NOTES:

* **api-client-support v0.4.1; apis v0.31.0, kit v1.43.0, guard-control
  v0.15.0.** No new server requirement.

BUG FIXES:

* **`authwise_asset_content` failed `Unauthenticated` (#39):** the
  provider attached the bearer to unary calls only, so `UploadAsset` and
  `DownloadAsset`, the asset content's two streaming calls, reached kit
  without one. Every create, update and refresh of the resource failed,
  while `authwise_asset` worked with the same credentials. Streaming calls
  now carry the bearer too. The acceptance stack now refuses any call,
  unary or streaming, that has no bearer, so a missing token fails the
  tests the way it fails against kit.
* The move from api-client-support v0.2.1 to v0.4.1 brings v0.3.0's
  renewal of the local `awctl auth login` through the refresh grant: the
  login is renewed rather than expiring after the access token's lifetime.
  Client-credentials auth is unchanged.


## 0.13.0 (October 13, 2026)

NOTES:

* **apis v0.31.0, kit v1.43.0, guard-control v0.15.0.** No new server
  requirement: the config data sources make no API call, and the configs
  they build are the ones kit already accepts. As in 0.12.0, service
  accounts need kit v1.43.0 and the rest works with kit v1.38.0.

FEATURES:

* **Typed config data sources (#38):** `authwise_issuer_config`,
  `authwise_realm_config`, `authwise_audience_config` and
  `authwise_endpoint_auth` build `authwise_issuer.config`,
  `authwise_realm.config`, `authwise_audience.config` and
  `authwise_endpoint.auth` from typed attributes, and expose the protojson
  as `json`. The attribute names are the message's fields in snake_case and
  are checked at plan, along with enum values, durations (Go strings such
  as `30m`) and the oneofs: an issuer takes at most one provider selector,
  an endpoint at most one auth scheme. Zero values are left out of `json`,
  as kit leaves them out of what it returns. They make no API calls, and
  the schemas come from the apis messages, so a field apis adds appears
  without a provider change. `authwise_realm_config` has no
  `authentication`, which belongs to `authwise_realm_authentication_policy`.
  `jsonencode` still works.
* The identifier-first, endpoint and authn examples, and the issuer,
  endpoint and provider docs, now use the data sources.

## 0.12.0 (October 12, 2026)

NOTES:

* **apis v0.31.0, kit v1.43.0, guard-control v0.15.0.** Built against apis
  v0.31.0. kit v1.43.0 is the first kit release that serves service accounts
  (kit#756) and their roles (kit#763), at central. The rest of the provider
  still works with kit v1.38.0.

FEATURES:

* **`authwise_service_account.roles` (#37, kit#763):** the roles the account
  holds at its tenant, by key. A service account may hold `tenant.admin`,
  `tenant.viewer` and `guardcontrol.admin`, and kit refuses any other; the
  refusal is shown on `roles`. When set, `roles` is authoritative: the
  account holds exactly these, it changes in place, and an empty set unbinds
  them all. Unset, the provider leaves the account's roles alone and reads
  them back. A tenant administrator can now give the account a role, which
  0.11.0 left to an operator.
* Destroying an account unbinds its `roles` first. kit still refuses while
  any other binding names it.
* The provider doc's "CI: a service account" now sets `roles` instead of
  having an operator write the binding.

## 0.11.0 (October 12, 2026)

NOTES:

* **apis v0.30.0, guard-control v0.15.0, kit v1.38.0.** Built against apis
  v0.30.0, which carries kit#756's service accounts. Every other resource
  still pairs with kit v1.38.0. The two service account resources need the
  first kit release after v1.40.1 that carries kit#756, served at central.

FEATURES:

* **`authwise_service_account` (#37):** a machine principal the tenant
  owns, for CI. It is a client of the admin issuer, created through the
  public tenancy service with a member seat at the tenant and no roles.
  `display_name` and `expires_at` replace it when changed, since nothing
  changes an account in place. It exposes `client_id`, `status` and its live
  `secrets` (id, created, expiry, never the plaintext), and imports by its
  name (`tenants/{t}/service-accounts/{c}`). kit refuses to delete it while
  a binding names it, and the error says to remove the binding first.
* **`authwise_service_account_secret` (#37):** the account's secret, minted
  once and kept in state as a sensitive attribute, like
  `authwise_client_secret`. It also returns the `token_url` and `audience`
  to use it with. Replace it to rotate (`keepers`): with `rotate` (the
  default) the other live secrets keep working for `grace` (24 hours
  unless set) and then lapse. Destroying it does not revoke the secret,
  because the tenancy service has no per-secret revoke. A secret that has
  expired or lapsed drops out of state, and the next apply mints another.
* **`authwise_client.owning_tenant_id`**, read-only: set on a service
  account's client.
* The provider doc's Authentication section gains "CI: a service account".
  Until kit#763 adds `roles`, binding a role to the account needs an
  operator: a tenant administrator holds no `access.bindings.create` in the
  estate audience.

## 0.10.0 (October 10, 2026)

NOTES:

* **apis v0.28.0, guard-control v0.15.0, kit v1.38.0.** Built against apis
  v0.28.0, whose only change to the provider's surface is guard-control's
  (guard-control#53). kit's surfaces are unchanged, so the provider still
  pairs with kit v1.38.0. The Guard resources need guard-control v0.15.0.

BREAKING CHANGES:

* **`authwise_guard_tenant` is gone (#36).** Under E22 (estate tenancy), a
  Guard tenant is created only through guard-control's mTLS tenancy
  listener, by awtenant and the portal worker. apis v0.28.0 removes
  `CreateTenant`, `DeleteTenant` and `ListTenantParents` from
  `GuardTenantAdminService`, so no bearer surface creates or deletes one.
  The same already holds for an Authwise tenant.
  * The Guard tenant's id (`gt-…`) now comes from awtenant. Set it as
    `tenant_id` on the Guard resources and data sources, the way the
    provider already references an Authwise tenant it does not create.
  * The `authwise_guard_tenant` and `authwise_guard_tenants` data sources
    stay and read a tenant by its name (`tenants/gt-…`) or list the ones
    the credential can see. Their `users` gains `tenant_id`.
  * To upgrade, remove the tenant from state (`terraform state rm
    authwise_guard_tenant.<name>`) and replace references to
    `authwise_guard_tenant.<name>.guard_tenant_id` with the id. A state
    that still holds one fails to plan, since the provider no longer has
    the type. Do not destroy it under 0.9.0 first: that deletes the tenant.

## 0.9.0 (October 9, 2026)

NOTES:

* **apis v0.24.0, guard-control v0.12.0, kit v1.38.0.** No dependency
  changes since 0.8.0. The provider still pairs with kit v1.38.0; the
  guard-catalog example below needs kit v1.40.0.
* **`examples/guard-catalog` is guard-control v0.12.0's.** Its 41
  permissions are regenerated from that version's `authz-permissions`:
  `tenants.register` and `tenants.unregister` are gone, `tenants.create`,
  `tenants.delete` and `tenants.list` are back, and `events.get`,
  `events.list` and `events.search` are new. It declares
  `guardcontrol.tenant` (under `tenant`) and `guardcontrol.network` (under
  `guardcontrol.tenant`), both PUSH. The role also carries kit's
  `access.resourceLinks.create`, `.delete` and `.list`, which are read from
  the catalog rather than created. The example needs kit v1.40.0 (E21,
  kit#738).

FEATURES:

* **`authwise_access_resource_type`**, with its singular and plural data
  sources: a resource type declared in an audience's Access catalog, with
  its `parent_type` and `expansion_mode` (`NONE`, `PUSH`, `PULL` or
  `PATH`). It is keyed by its name, like a permission, and every other field
  changes in place.

## 0.8.0 (October 9, 2026)

NOTES:

* **apis v0.24.0, guard-control v0.12.0.** Built against apis v0.24.0. kit's
  surfaces the provider uses are unchanged, so kit v1.38.0 is still the kit
  release this pairs with. The Guard resources need guard-control v0.12.0,
  and do not work against earlier versions.

BREAKING CHANGES:

* **Guard tenants are Guard's own (#35).** Built against apis v0.24.0, whose
  guard-control (v0.12.0, guard-control#41) removed `RegisterTenant` and
  `UnregisterTenant`. A Guard tenant is now an entity of Guard's (`gt-…`)
  created under a parent kit tenant through `GuardTenantAdminService`.
  Against guard-control v0.12.0, 0.7.0's `authwise_guard_tenant` fails with
  Unimplemented.
  * `authwise_guard_tenant` takes `parent_tenant_id` (the kit tenant) and
    `users` (`issuer`, `audience`, `access_endpoint`: where the tenant's
    people sign in and are decided). Both are set at create only, so
    changing either replaces the tenant. `guard_tenant_id` is now assigned
    by guard-control and read-only. `created_by` is read back. Destroying it
    deletes the tenant, and guard-control's refusal while the tenant has
    networks or users is shown as it is.
  * The other Guard resources and the Guard list data sources now require
    `tenant_id`, and it must be a Guard tenant's id
    (`authwise_guard_tenant.<name>.guard_tenant_id`). They no longer inherit
    the provider's `tenant_id`, which is a kit tenant's.
  * A tenant registered under 0.7.0 has no equivalent. Remove it from state
    and create the Guard tenant again, or import one created elsewhere by
    its name (`tenants/gt-…`).

FEATURES:

* `authwise_guard_node` and `authwise_guard_relay` read back
  `last_seen_at`, which is read-only.

## 0.7.0 (October 7, 2026)

NOTES:

* **apis v0.22.0, guard-control v0.8.1.** Built against apis v0.22.0, which
  adds Guard's admin API and changes nothing else; kit v1.38.0 is still the
  kit release this pairs with. The Guard resources need guard-control
  v0.8.1.
* **The Registry groups the pages (#31).** Every resource and data source
  page now carries one of five subcategories: Identity, Sign-in providers,
  Factors, Access and Guard. `make docs` fills them in after tfplugindocs,
  from `provider.Subcategory`, and a unit test fails when a registered type
  has none.

FEATURES:

* **Guard (#32).** The provider manages Guard, the mesh VPN, over
  guard-control's API:
  * `authwise_guard_tenant` registers a kit tenant with Guard, by its AWID
    (`guard_tenant_id`). Destroying it unregisters the tenant, which
    guard-control refuses while the tenant has networks or users.
  * `authwise_guard_network`: a mesh in the tenant. Leave `cidr` out for the
    whole of 100.64.0.0/10. Changing it replaces the network.
  * `authwise_guard_relay`: `url`, `ca_cert_pem`, `region` and `priority`.
  * `authwise_guard_resource`: a `subnet`, `host` or `application` and its
    `address`. `serving_node_ids` is read-only. The serving nodes are an
    authoritative set of node names in `authwise_guard_resource_nodes`.
  * `authwise_guard_node`: a server's node, registered ahead of time.
    Without a `public_key` it is `PENDING`, and its one-time `auth_code`
    (sensitive, kept in state like an invite's code) enrols the server.
    With one it is `ACTIVE` at once. `address` is allocated when left out
    and changing it replaces the node. Enrolment writes `public_key` and
    `endpoint`, which read back without a diff. `state`, `roles`,
    `allowed_ips`, `owner_id` and `auth_code_expires_at` are read-only.
    `:issueAuthCode` and `:revoke` are not modelled. People's nodes join by
    invite and are not terraform's.
  * `authwise_guard_node_grants`: what a node may reach, the resources and
    nodes of its network, as an authoritative set. A grant an invite gave
    the node is removed unless listed.
  * `authwise_guard_invite` is create-only: changing anything replaces it.
    `code` and `url` are shown once and kept in state, sensitive. A spent or
    expired invite reads back without a diff. Replace it
    (`-replace=authwise_guard_invite.x`) to issue another. An imported
    invite has neither.

  Each has a singular and a plural data source. The provider's new
  `guard_endpoint` (or `AUTHWISE_GUARD_ENDPOINT`) is guard-control's gRPC
  address. The same bearer goes to it as to `endpoint`. Unset, a Guard
  resource fails at plan and a Guard data source at read. On Guard
  resources, `network_id` is required: there is no provider default for
  it. A Guard tenant's id attribute is `guard_tenant_id`, and a network's
  `guard_network_id`.
* **`examples/guard`** builds a network from the tenant down to a gateway
  server serving the office subnet, and an invite.
  The acceptance suite applies it in one configuration with
  `examples/guard-catalog`.

FIXES:

* **`examples/guard-catalog` carries guard-control v0.8.1's 37
  permissions.** It had 31 from an older release: the six `clients.*`
  permissions that no longer exist, and none for relays, invites,
  `networks.enrol`, `nodes.associateGrants` or `nodes.issueAuthCode`. A
  role built from it could not manage relays or invites.

## 0.6.0 (October 7, 2026)

NOTES:

* **kit v1.38.0.** This release pairs with kit v1.38.0 and is built against
  apis v0.21.0. It needs kit v1.38.0: an older kit still expects the single
  `grant_type`, and the client fields below do not exist there. Within that,
  recovery came in kit v1.34.0 and bot protection and the SMS policy in
  v1.36.0. kit v1.38.0 is a reset release for clients (see its CHANGELOG),
  so clients are recreated rather than migrated in place.
* **The Omni rename (kit#223) changes nothing here.** apis renames
  `CLASSIFICATION_CUSTOMER` to `CLASSIFICATION_OMNI`, but classification is
  a tenant field and the provider has no tenant resource or data source.

BREAKING CHANGES:

* **`authwise_client.grant_type` is replaced by `grant_types` (apis
  v0.21.0, kit#404).** The same goes for the `authwise_client` and
  `authwise_clients` data sources. `grant_types` is a list of RFC 7591
  values:
  * `["authorization_code", "refresh_token"]` for an application that
    refreshes. A kit v1.38.0 server issues a refresh token only to a client
    that lists `refresh_token`, so `"authorization_code"` alone no longer
    implies it.
  * `["client_credentials"]` for a service.
  * `["saml_idp"]` for a SAML relying party. These were
    `grant_type = "authorization_code"` before, as in `examples/saml`.

  A configuration that sets `grant_type` fails at plan. Rewrite it, as the
  examples now do.
* **A public client holds no secret.** An application's
  `token_endpoint_auth_method` defaults to `none`, and kit refuses an
  `authwise_client_secret` for a `none` client. An application that holds
  a secret must set `token_endpoint_auth_method` to `client_secret_basic`
  or `client_secret_post`. A service defaults to `client_secret_basic`, so
  a `client_credentials` client with a secret needs no change beyond
  `grant_types`.

FEATURES:

* **`authwise_client` says what a client may do (apis v0.21.0, kit#404).**
  New optional, computed attributes, also on both client data sources:
  * `kind`: `CLIENT_KIND_APPLICATION`, `CLIENT_KIND_SERVICE` or
    `CLIENT_KIND_AGENT`. kit derives it from `grant_types` when omitted:
    `client_credentials` alone is a service, anything else an application.
  * `token_endpoint_auth_method`: `client_secret_basic`,
    `client_secret_post` or `none`. kit derives it from `kind` when omitted.
    `private_key_jwt` is refused until kit#411.
  * `status`: `CLIENT_STATUS_ACTIVE` (the default), `CLIENT_STATUS_DISABLED`
    or `CLIENT_STATUS_QUARANTINED`. A client that is not active is refused
    at the token endpoint, and its tokens introspect inactive.
  * `expires_at`: an RFC 3339 timestamp. Once it is reached, the client is
    refused as if disabled.

  What kit derives lands in state and is kept, so a later change to
  `grant_types` does not re-derive `kind` or the method. If you move a
  client between an application and a service, set them explicitly.
* **`authwise_realm` config accepts `recovery` (apis v0.19.0).**
  Self-service password reset: `selfServiceReset`, `resetTtl` (5 minutes to
  24 hours, written in seconds such as `"1800s"`; omit it for kit's one-hour
  default) and `supportContact`.
* **`authwise_realm` config accepts `botProtection` and `sms` (apis
  v0.20.0).** `botProtection` takes `mode` (`OFF` or `ALWAYS`), `provider`
  (`TURNSTILE`, `HCAPTCHA` or `ENDPOINT`), `siteKey`, `secretRef`
  (`{ name = authwise_secret.x.name }`, which also orders the realm after
  the secret), `endpointName`, `failMode`, `timeout` and
  `refuseDisposableSignup`. `sms` takes `allowedRegions`, `deniedRegions`
  and `sendsPerPrefixPerHour`. kit refuses `ADAPTIVE`, `ALWAYS` with no
  provider, a vendor provider without both keys, and a region that is not
  ISO 3166-1 alpha-2. As with the rest of the JSON config, leave zero values
  such as `failMode = "CLOSED"` out: kit omits them on read, and an explicit
  one plans a diff on every run.

## 0.5.0 (October 4, 2026)

NOTES:

* **kit v1.32.0.** This release pairs with kit v1.32.0 and is built against
  apis v0.18.0. It needs kit v1.32.0: against an older kit, `is_default`
  and an issuer's appearance do not work, and `trust_upstream_email_verified`
  needs kit v1.30.0.

BREAKING CHANGES:

* **`authwise_user`: `email`, `email_verified`, `phone_number` and
  `phone_number_verified` are read-only (kit#662, kit#666).** kit derives
  them from the account's proven identifiers and refuses them on every user
  write, whatever the value. A configuration that sets one now fails at
  plan. Remove them, and give a user an address through an invitation
  (`InviteUser`). The provider no longer sends them on create or update, so
  updating a user who has an address works.
* **`authwise_issuer.appearance_profile_id` is removed (kit#680).** An
  issuer's appearance is now whichever of its appearance profiles is the
  default. To migrate, delete `appearance_profile_id` from the issuer and
  set `is_default = true` on the profile it named. A client's or audience's
  `appearance_profile_id` is unchanged and still overrides the issuer's
  default.

FEATURES:

* **`authwise_appearance_profile` gains `is_default` (kit#680).** An issuer
  with any profiles always has exactly one default, and kit keeps it that
  way:
  * Its first profile becomes the default without asking, and reads back
    `true`.
  * Set `is_default = true` on the one profile that should be the default,
    and leave it out on the others. `is_default = false` is refused at plan,
    because kit cannot honour it.
  * To move the default, set it on the new profile and remove it from the
    old one, in one apply. The provider moves it with kit's `:makeDefault`
    rather than writing the flag, which kit refuses.
  * kit refuses to delete the default while the issuer has other profiles.
    When they are all destroyed together, the provider retries the
    default's delete for up to a minute while the others go. It fails after
    that if the others remain, for example if the default is the only one
    removed from configuration, or if the default depends on another
    profile, which Terraform then destroys later. With `-parallelism=1`, a
    full destroy can also time out if Terraform deletes the default first.

* **`authwise_provider` gains `trust_upstream_email_verified` (kit#663).**
  It is an optional bool and defaults to false. It makes kit count the
  upstream's verified email as its own proof of the address. kit refuses
  it on a type with no upstream: `usernamePassword`, `magicLink`,
  `smsCode`, `passkey` and `dummy`. The `authwise_provider` and
  `authwise_providers` data sources read it.
* **`authwise_user` gains `credentials_changed_at` (apis v0.15.0).** It is
  read-only, and the `authwise_user` and `authwise_users` data sources read
  it too.

## 0.4.0 (September 30, 2026)

NOTES:

* **kit v1.25.0.** This release pairs with kit v1.25.0 and is built
  against apis v0.13.0. kit v1.25.0 is the first release that carries
  kit#633, which `link_by_verified_email` needs.

FEATURES:

* **`authwise_provider` gains `link_by_verified_email` (#29, kit#633).**
  It is an optional bool and defaults to false. It lets a person who signs
  in through this upstream with a verified email link to the account that
  already holds that email, once they confirm with the account's password.
  kit refuses it on a type with no upstream: `usernamePassword`,
  `magicLink`, `smsCode`, `passkey` and `dummy`. The `authwise_provider` and
  `authwise_providers` data sources read it.

## 0.3.0 (September 30, 2026)

NOTES:

* **kit v1.24.0.** This release pairs with kit v1.24.0 and is built against
  apis v0.12.0, the version 0.2.0 used. kit v1.24.0 is the first release
  that deletes an asset's file (kit#54). Its object-storage installs also
  need platform v1.13.0, or platform-hosted v0.9.0 on hosted installs.
  Against an older kit or platform, uploads and refreshes work, but
  destroying an `authwise_asset_content` fails.

FEATURES:

* **New resource `authwise_asset_content` (#28).** The file behind an
  `authwise_asset`. `authwise_asset` manages only the asset's metadata, and
  until now the provider had no way to upload the bytes the hosted pages
  serve at its `path`. Set `source` (a local file) or `content_base64`.
  `content_sha256` tracks the content: editing the file plans an in-place
  update that uploads it again, and a file changed on the server shows as
  drift. Destroying it removes the file and leaves the asset.

## 0.2.0 (September 29, 2026)

NOTES:

* **kit v1.23.1.** This release is built against apis v0.12.0, the apis
  version kit v1.23.1 serves. Use v1.23.1 rather than v1.23.0, whose images
  were published incomplete. kit v1.22.x has no in-place upgrade to
  v1.23.x: drop the store and let bootstrap recreate it.
* **kit#620 refuses an out-of-scope reference at apply.** A bare-id `*_id`
  field naming a row outside the writer's scope is refused on create and
  update as `InvalidArgument`: `<field>: no <noun> <id> in scope`, the same
  whether the row is missing or belongs to another issuer or tenant. The
  fields are a client's `audience_id` and `appearance_profile_id`, an
  audience's or issuer's `appearance_profile_id`, the issuer config's
  `account_client_id`, an appearance profile's `theme_id`, the SAML
  certificate ids, and a binding's `condition_id`. A configuration that
  applied against v1.22.x with a dead reference (a literal id of an
  audience that does not exist, say) now fails there instead.
FEATURES:

* **Ids and references (tfinfra v0.0.16, #25, #26).** Additive: nothing is
  renamed, and a split written before still works.
  * Every resource, singular data source and plural data source item now
    exports its own id as `<type>_id`, the last segment of `name`:
    `audience_id` on `authwise_audience`, `realm_id` on `authwise_realm`,
    `client_id` on `authwise_client`, `client_secret_id` on
    `authwise_client_secret`, and so on. It is computed, and a refresh
    fills it into existing state. On the caller-named resources
    (`authwise_domain`, `authwise_scope`, `authwise_access_permission`,
    `authwise_access_role`) it is the required input it already was.
  * A `*_id` attribute takes another resource's `<type>_id`, so a
    reference no longer splits `name`:

    ```terraform
    # before
    audience_id = element(split("/", authwise_audience.api.name), 5)

    # now
    audience_id = authwise_audience.api.audience_id
    ```

    A `*_ref = { name = … }` block and the association resources still take
    `name`. The README states the rule.
  * Reference attributes are checked by id prefix in plan: the parent
    attributes (`tenant_id` `t-`, `issuer_id` `i-`, `realm_id` `r-`,
    `audience_id` `a-`, `client_id` `c-`, on every resource, plural data
    source and the provider block), a client's `audience_id` and
    `appearance_profile_id` (`ap-`), an audience's and issuer's
    `appearance_profile_id`, an appearance profile's `theme_id` (`th-`) and
    a binding's `condition_id` (`axc-`). A full name pasted into one fails
    in plan, and the error names the attribute to reference instead. This
    is the plan-time half of kit#620. The SAML configs'
    `*_certificate_id` fields are not checked, since kit also takes a
    certificate's `name` there, but the examples now pass
    `certificate_id`.
  * Every `element(split(...))` in the examples, docs and README now reads
    the attribute.

* **`authwise_client_secret` (apis v0.12.0, kit#617, #18).** A client's
  secret, minted through `MintClientSecret`. kit returns the secret exactly
  once, as `<id>_<plaintext>`, so the sensitive `secret` attribute is kept
  in state and carried across every refresh. Treat the state as sensitive.
  `expires_at` changes in place and the secret keeps working. kit offers no
  rotate verb, so rotate by changing a value in `keepers`, which replaces
  the resource; with `create_before_destroy` the successor is minted before
  the old secret is deleted. `terraform import` cannot recover the secret.
  `authwise_client_secrets` lists a client's secrets, without the secret;
  there is no singular data source.

  ```terraform
  resource "authwise_client_secret" "ci" {
    client_id = authwise_client.ci.client_id
    keepers   = { rotation = "2026-09" }

    lifecycle {
      create_before_destroy = true
    }
  }
  ```

## 0.1.0 (September 29, 2026)

NOTES:

* The provider now builds against `git.authwise.com/authwise/apis` (v0.4.0),
  which is `api-client-go` renamed — the published module stopped being a
  client library when kit's `.proto` sources joined the generated stubs. No
  practitioner-visible change; the package layout is identical.

FEATURES:

* **Plural data sources.** Every resource now has one, for example
  `authwise_realms`, `authwise_providers` and `authwise_access_permissions`.
  Each lists every object under one parent: the parent's `tenant_id` /
  `issuer_id` / `realm_id` / `audience_id` are optional and fall back to
  the provider defaults. The objects arrive as a list carrying the same
  attributes as the singular data source, caller-chosen ids included, and
  every page of the API's results is read. There is no server-side filter
  yet; filter with a `for` expression:

  ```terraform
  data "authwise_providers" "all" {
    realm_id = "r-01"
  }

  locals {
    saml = [for p in data.authwise_providers.all.providers : p.name if p.provider_type == "saml"]
  }
  ```

* **Social and enterprise sign-in (apis v0.8.0, kit#587, #20).**
  * New config data sources:
    * `authwise_provider_apple`: Sign in with Apple. The `.p8` key is an
      `authwise_secret` named by `private_key_ref`.
    * `authwise_provider_oidc`: discovery-driven OpenID Connect from
      `issuer`, for Okta, Auth0, Entra, Keycloak, Ping and another
      Authwise, with `endpoints` to pin what discovery does not give.
    * `authwise_provider_oauth`: OAuth 2.0 without an id_token. It reads a
      userinfo document through a claim map, and both `identifier_source`
      and `claim_map` are required.
  * The seven reshaped data sources take the new fields; see BREAKING
    CHANGES.
  * `examples/social` has Google, Microsoft, GitHub, Apple, Okta (as
    `oidc`) and Discord (as `oauth`) on one realm. Each client secret is
    held by reference. The acceptance suite applies it and checks that no
    secret material reaches a provider row or state.

* **Identifier-first login (apis v0.11.0, #24).** Additive. The issuer's
  `multiRealmProviderSelector` is now a routing selector. The login page
  asks for an identifier, and ordered rules match it by domain or CEL
  condition and route it to a realm, optionally to one provider in it.
  Everything else goes to a required `defaultTarget`. It is written through
  `authwise_issuer.config` with `jsonencode`.
  * `docs/resources/issuer.md` documents the selector, what kit refuses,
    and how to write the JSON: lowerCamel keys, zero values left out (omit
    `kind` for EMAIL), and the selector written whole.
  * `examples/identifier-first` has a consumer realm as the default and a
    partner domain routed to a SAML realm. The acceptance suite applies it.
  * kit refuses a selector without `defaultTarget`, which is new in apis
    v0.11.0. No such selector could have worked before.

* **Passwordless primaries (kit#194, kit#195, #21).** Additive; both
  provider types are live in every shipped kit profile.
  * `authwise_provider_magic_link` builds a `magicLink` provider's config:
    `code_length` (6–8), `ttl` (a duration, `"10m"`), `mode`
    (`LINK_AND_CODE` or `CODE_ONLY`) and `identifier_attribute` (`email`
    only). Every field has kit's default when unset.
  * `authwise_provider_passkey` gives a `passkey` provider its `any`
    envelope. The config has no fields. The provider signs nobody in
    without an enabled `webauthn` factor on the realm, and the data
    source's description says so.
  * `examples/passwordless` has a password-or-magic-link realm and a
    passkey realm with its webauthn factor. The acceptance suite applies it.
  * Config data source inputs now describe how to write a value whose type
    does not say, such as a duration or a JSON document (tfinfra v0.0.12).

* **Endpoints describe their TLS, their deadline and a kit-signed token
  (kit#603, #22).** Requires `apis` v0.10.0 and kit >= 1.22.0. Additive: an endpoint written
  before this reads the same.
  * `authwise_endpoint` gains `tls`, a typed nested attribute:
    `ca_pem`, `server_name`, `insecure_skip_verify` and
    `client_certificate`, which names an `authwise_certificate` holding a
    private key and presents it for mTLS.
  * `authwise_endpoint` gains `timeout`, the provider's first duration
    attribute. It is a string in Go duration syntax (`"5s"`, `"1.5s"`,
    `"500ms"`, `"1m"`) and keeps the spelling written. An import reads the
    protojson form (`"60s"`). Needs tfinfra's Duration support.
  * `auth` takes the new `kitToken = { issuer, audience }` scheme: kit signs
    a token from the named issuer, and no secret is stored anywhere.
  * `docs/resources/endpoint.md` documents each `auth` scheme with
    `jsonencode`, including the lowerCamel keys (`kitToken`). It also
    covers `insecure`, which means plaintext, applies to gRPC only, and is
    refused on REST.
  * With `apis` v0.10.0 (kit v1.22.0), kit refuses to delete an endpoint
    while anything names it, and refuses to delete a certificate or issuer
    while an endpoint uses it. The error names the holder. The docs cover
    destroy ordering: a reference, even inside `jsonencode`, orders the
    destroy, and a literal name string needs `depends_on`. The acceptance
    stub now enforces the same refusals and serves `:check` and
    `:referrers`.
  * `endpoint_type = "REST"` can be written explicitly. REST is the
    enum's zero value, and until tfinfra v0.0.13 an explicit zero read back
    as null and failed the apply. Any enum's explicit zero now reads back as
    written, and so does a duration's spelling inside a nested attribute
    such as `tls`.
  * `examples/endpoints/{bearer,kit_token,mtls}` are applied by the
    acceptance suite. The example harness now copies an example's
    `file()` inputs along with its `main.tf`.

* **Authn + secrets (kit#544, #19).** Requires `apis` v0.7.0 and a kit
  built from `develop` (no kit release carries these RPCs yet).
  * `authwise_factor` — a second step the realm offers
    (`tenants/{t}/realms/{r}/factors/{f}`), with `factor_type` fixed at
    creation and `status` `active` / `disabled`. Disabling is not deleting:
    enrolled authenticators survive a disable, not a destroy. Its per-type
    `config` is built by the new `authwise_factor_totp`,
    `authwise_factor_webauthn`, `authwise_factor_duo` and
    `authwise_factor_external` config data sources.
  * `authwise_realm_authentication_policy` — the realm's rules (CEL), floor,
    enrollment, remembered devices, session, throttle, risk and acr levels,
    managed apart from `authwise_realm` so the two never overwrite each
    other.
  * `authwise_secret` rewritten for kit's sealed secrets: the material goes
    in through the write-only `payload_wo` (Terraform >= 1.11) and is never
    stored in state; bumping `payload_wo_version` rotates it through
    `:addVersion`. `external = { store, key }` selects an operator store
    (refused by kit until kit#372). kit refuses to delete a referenced
    secret, and the provider says how to fix it.
  * **kit's warnings reach the apply** (kit#586). kit accepts some writes
    it doubts — a rule requiring a factor type no active factor offers —
    and says so in an `authwise-warning` response header. Realm, factor and
    policy writes now show those as Terraform warnings instead of leaving
    them in kit's log.
  * `authwise_realm_authentication_context_schema` data source — the CEL
    variables a rule may read, the factor types the kit build runs, and the
    realm's current policy warnings, for a `check` block.
  * `examples/authn` — factors, the Duo secret by reference, the policy and
    the warnings check, applied by the acceptance suite.
  * `authwise_scope_access_permissions` — a scope's access-permission set,
    over the new `AssociateAccessPermissionsToScope` pair.
  * `authwise_endpoint` gains `auth` (bearer, basic or header, each naming
    a secret), as a protojson document.
  * Picked up from `apis` v0.6.0 along the way: `display_name` on
    `authwise_access_role`, `layout` on `authwise_theme`.
* **New resources:** `authwise_access_permission`, `authwise_access_role`,
  `authwise_access_role_access_permissions`, `authwise_access_condition`,
  `authwise_access_binding` — the audience-scoped Access catalog. Requires
  kit >= 1.10.0, whose role→permission listing is audience-scoped (kit#312).
* **New data sources:** the singular reads for the four Access entities.
* `authwise_access_binding` resolves `role_name` in the binding's own
  audience before writing: the API accepts a binding naming a role that does
  not exist there and it silently grants nothing (kit#296).
* `examples/guard-catalog` — guard-control's prerequisite catalog end to end
  (31 permissions, the role and its associations, a root-anchored binding,
  the console audience and OIDC client), applied by the acceptance suite.

BREAKING CHANGES:

* **Access bindings are unique per grant (kit#616).** Against a kit with
  kit#616, two `authwise_access_binding` resources that declare the same
  grant fail on apply with `ALREADY_EXISTS`, even if they differ only in
  `expires_at`. A grant is its audience, subject, role, resource and
  condition. Changing `expires_at` alone updates the binding in place, so
  extending a grant never collides with itself.
* **The social provider configs take `apis` v0.8.0's shapes**, which the
  bump to v0.9.0 brings in. No kit install could hold a working row of
  these types, so what breaks is configuration, not stored data:
  * `authwise_provider_dropbox` is removed. Dropbox is not an identity
    provider, and kit refuses the type.
  * `scope` becomes a `scopes` list on `authwise_provider_google`,
    `_microsoft`, `_github`, `_facebook`, `_okta`, `_auth0` and
    `_linkedin`.
  * The parameters kit only forwarded move to `authorization_params`:
    Google's `prompt`, Microsoft's `prompt_style` (send it as `prompt`),
    and GitHub's `allow_signup`, `prompt` and `display`.
  * Okta's and Auth0's `tenant_url` becomes `issuer`.
  * Facebook's `user_fields` becomes the `fields` list.
  * LinkedIn's `include_granted_scopes` is removed.

  The new `claim_map`, `authorization_params` and `identifier_claim`
  attributes come with these changes.
* **The identity role surface is gone** (`apis` v0.6.0 removed its RPCs;
  roles and permissions live in the Access catalog now):
  `authwise_role`, `authwise_permission`, `authwise_user_roles`,
  `authwise_client_roles`, `authwise_role_permissions` and
  `authwise_scope_permissions` are removed, with the `authwise_role` and
  `authwise_permission` data sources. Use `authwise_access_role`,
  `authwise_access_permission` and `authwise_access_role_access_permissions`,
  and `authwise_scope_access_permissions` for a scope's grants. Remove the
  old resources from state with `terraform state rm` — the API that could
  delete them no longer exists.
* **Client secrets are references.** The social provider config data
  sources (`authwise_provider_google`, `_microsoft`, `_github`, `_linkedin`,
  `_facebook`, `_dropbox`, `_okta`, `_auth0`) replace `client_secret` with
  `client_secret_ref = { name = authwise_secret.x.name }` (kit#370): kit no
  longer stores or returns the plaintext.
* **`authwise_secret`'s `value` and `encoding` are removed** — kit removed
  both fields (kit#369). Move the material to `payload_wo`. Existing
  secrets keep their material; importing one does not recover it, since
  nothing returns it.
* **`authwise_realm` refuses an `authentication` key in `config`**; declare
  an `authwise_realm_authentication_policy` instead.

* The `logging` attribute is removed from `authwise_interactive_client_config`.
  It carried a `LoggingConfig` JSON document — a log level plus three flags —
  that kit accepted, validated, persisted and echoed back, and that nothing in
  kit ever read. Log level is set by the server's `LOG_LEVEL` environment
  variable; there was never a path from this attribute to it. Remove it from
  your configuration: it has never had an effect, so nothing about the running
  system changes when you do. kit removed the field in `e6269682` and reserved
  both its field number and its JSON name, so state and stored configuration
  still carrying the key are read back unchanged.

* `authwise_domain` and `authwise_scope` gain required `domain_id` /
  `scope_id` attributes. kit keys both by a caller-supplied name, which the
  provider had no way to send — it created rows under an empty key — so
  neither resource could be used before this release.
* `authwise_appearance_profile` is issuer-scoped, matching kit
  (`tenants/*/issuers/*/appearance-profiles/*`): it gains an `issuer_id`
  attribute, its parent gains the issuer segment, and its import IDs use
  the `appearance-profiles` collection rather than `appearanceProfiles`.
  Import was the only operation the old collection name reached, and it
  rejected every real name.
