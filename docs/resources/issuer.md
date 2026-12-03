---
page_title: "authwise_issuer Resource - Authwise"
subcategory: "Identity"
description: |-
  An OAuth 2.0 / OpenID Connect issuer: the login a set of applications shares, with its token lifetimes and which realm or realms people sign in to (config). It answers at the hosts its authwise_issuer_domain_bindings name (kit#911). Its pages use its default theme variant (authwise_theme_variant.is_default), or the tenant's default theme when it has none.
  status is active (the default) or disabled: sign-in, token issue, discovery and every hosted page on a disabled issuer's hosts stop at once. Changing it is made in place and keeps everything under it; kit 1.91.0 or later (the identity.object-status feature), and the administration tenant's own objects cannot be turned off.
---

# authwise_issuer (Resource)

An issuer is the login that a set of applications share: its token lifetimes, and which realm or realms people sign in to. Routing
between realms lives in `config`, in one of three provider selectors:

| selector | when |
| --- | --- |
| `single_realm_provider_selector` | every login goes to one realm |
| `multi_realm_provider_selector` | **identifier-first**: the login page asks for an identifier, and ordered rules route it to a realm |
| `external_provider_selector` | an endpoint decides |

Build `config` with the `authwise_issuer_config` data source and pass its
`json`.

## Example Usage: identifier-first login

In this example, consumers sign in with a password. Anyone at
`partner-co.example`, or any subdomain of it, goes straight to the partner's
SAML connection. The whole configuration, realms and providers included,
applies as it is from
[`examples/identifier-first`](../../examples/identifier-first). The
acceptance suite runs it the same way.

```terraform
data "authwise_issuer_config" "login" {
  multi_realm_provider_selector = {
    realm_names = [
      authwise_realm.consumers.name,
      authwise_realm.partner.name,
    ]

    identifier = {
      label = "Work or personal email" # kind left out: EMAIL
    }

    rules = [
      {
        name    = "partner-co"
        domains = ["partner-co.example", "*.partner-co.example"]
        target = {
          realm_name    = authwise_realm.partner.name
          provider_name = authwise_provider.partner_saml.name
        }
      },
    ]

    default_target = {
      realm_name = authwise_realm.consumers.name
    }
  }
}

resource "authwise_domain" "login" {
  hostname = "login.example.com"
}

resource "authwise_issuer" "login" {
  config = data.authwise_issuer_config.login.json
}

resource "authwise_issuer_domain_binding" "login" {
  issuer_id = authwise_issuer.login.issuer_id
  domain_id = authwise_domain.login.domain_id
}
```

## The routing selector

`multi_realm_provider_selector` holds four fields:

- **`realm_names`**: the realms this issuer serves, as realm names. Every
  target must name one of them. Invitations and SCIM admission read this
  list too.
- **`identifier`**: the identifier screen. It has two fields:
  - `label`: when empty, the label follows `kind` ("E-mail address" or
    "Username").
  - `kind`: `EMAIL` (the default; leave it out), `USERNAME` or `ANY`.
- **`rules`**: an ordered list, where the first match wins. Each rule has:
  - `name`: unique within the selector. Each login's audit row records it
    as `routing_rule`.
  - `domains`: exact (`partner.example`) or subdomain (`*.partner.example`,
    which does not match `partner.example` itself). They must be
    lower-case A-labels. The identifier's domain is the part after its last
    `@`.
  - `condition`: a CEL expression over `identifier`, `local_part` and
    `domain` that returns a bool, such as
    `local_part.endsWith(".ext")`. When a rule has both domains and a
    condition, both must hold.
  - `target`: `realm_name`, plus an optional `provider_name` in that realm.
    Without `provider_name`, the realm's own selection applies: username and
    password when present, else its only provider, else a choice.
- **`default_target`**: where an identifier that matches no rule goes.
  **Required.**

kit refuses a selector it could not honour, and the error names the field,
for example `config.multi_realm_provider_selector.rules[0].domains: …`. It
refuses:

- a selector with no `default_target`, such as one with only `realm_names`;
- a target outside `realm_names`, a realm of another tenant, or a provider
  outside its target realm;
- a rule with no name, a duplicate name, or neither domains nor a
  condition;
- a malformed domain, or a condition that does not compile to a bool;
- a domain rule after an earlier rule without a condition has already
  taken that domain;
- any domain rule on a `USERNAME` identifier, since a username has no
  domain.

## The account page

Each issuer has an account page where people manage their own password,
passkeys and sessions. That page signs in through an application of the
issuer, the "Account Security" application. kit creates it when the issuer
gets its first audience, because an application needs one. Its id reads back
in `account_client_id`, which is output only. Nothing in `config` needs
to name it, and an issuer that sets `config` does not drift.

The issuer is created before its first audience, so in the apply that
creates both, `authwise_issuer.x.account_client_id` is still empty. The
next refresh fills it in. To use the id in that same apply, read the
issuer back through the data source, ordered after the audience:

```terraform
resource "authwise_issuer" "login" {
  config = data.authwise_issuer_config.login.json
}

resource "authwise_audience" "api" {
  issuer_id    = authwise_issuer.login.issuer_id
  display_name = "https://api.example.com"
}

# Read after the audience, so the account application exists.
data "authwise_issuer" "login" {
  name       = authwise_issuer.login.name
  depends_on = [authwise_audience.api]
}

output "account_client_id" {
  value = data.authwise_issuer.login.account_client_id
}
```

To have the account page sign in through an application of your own, set
`account_client_id` (its `client_id`) in `config`. It takes precedence over
the engine's application.

## Where the issuer answers

An issuer has no host of its own (kit#911). It answers through
`authwise_issuer_domain_binding`s, each a domain of the tenant and a path,
and each its own issuer URL (`iss`): `https://<hostname><path>`. An issuer
may have none (it is unreachable until bound), one, or several, and one
domain serves several issuers at different paths. One host and path serve
one issuer: binding a second there is refused with `BINDING_TAKEN`.

A binding's `path` is `""` (or left out), the root of the domain, or one or
more segments such as `/customers` or `/a/b`, which kit routes since
kit#876: `https://login.acme.com/customers` is an issuer of its own beside
the host's root. kit stores the path exactly as written and converts
nothing, so it refuses `"/"`, a trailing slash, an empty segment, `?` and
`#` at apply rather than rewriting them; the provider checks that form at
plan.

A path whose first segment kit serves on every host is reserved, and kit
refuses it with `issuer path reserved`:
`/.well-known`, `/authorize`, `/oauth`, `/userinfo`, `/api`, `/_ui`, `/assets`, `/account`, `/login`, `/logout`, `/recover-password`, `/health`, `/saml`, `/recovery`, `/magic-link`, `/forgot-password`, `/uiassets` and `/admin`. `/admin` is the tenant's home
administration console.

`domain_id` and `path` on the issuer are deprecated. On create they make
the issuer's first binding, which kit then holds, and they keep the values
the issuer was created with: changing them replaces the issuer. `bindings`
lists where the issuer answers now, and `domain_name` is the first
binding's hostname. `domain_name` and `path` follow the issuer's first
binding, its home, and not `preferred_binding_id`, which governs mailed
links only.

## The host in mailed links

Links that kit mails, such as an invitation's accept button, a password
reset or an address verification, use one of the issuer's bindings: the
first unless told otherwise. If your applications sign in on a custom
domain, that may be the wrong host. An invitation accepted on the native
host leaves the person signed in there, and the application, signing in on
the custom host, asks for their e-mail address again.

`authwise_issuer_preferred_binding` points the links at the binding on the
custom domain. It is a resource of its own because a binding names its
issuer, so the issuer naming the binding back would be a cycle.
`preferred_binding_id` here reads the value back.

```terraform
resource "authwise_domain" "custom" {
  hostname = "auth.example.com"
  custom   = true
}

resource "authwise_issuer_domain_binding" "custom" {
  issuer_id = authwise_issuer.login.issuer_id
  domain_id = authwise_domain.custom.domain_id
}

resource "authwise_issuer_preferred_binding" "login" {
  issuer     = authwise_issuer.login.name
  binding_id = authwise_issuer_domain_binding.custom.issuer_domain_binding_id
}
```

## Writing `config`

`config` is the protojson encoding of `IssuerConfig`.

- **`authwise_issuer_config` builds it.** Its attributes are the message's
  fields in snake_case, checked at plan: a misspelt field, an unknown
  `kind` or a second selector fails there, not at apply. Its `json` leaves
  zero values out, as kit does when it returns them.
- **The selector is written whole.** Any change to it replaces the whole
  member. kit refuses a partial update below
  `config.multiRealmProviderSelector`, and the provider never sends one.
- **References order the plan.** Naming `authwise_realm.x.name` and
  `authwise_provider.y.name` in the data source creates the realms and
  providers first, and destroys them last.
- **`jsonencode` works too.** Its keys are then lowerCamel, such as
  `multiRealmProviderSelector` and `defaultTarget`, because the value kit
  returns is compared with the value you wrote. Leave zero values out
  rather than writing them: kit omits them when it returns them, so an
  explicit `kind = "KIND_UNSPECIFIED"`, `label = ""` or `domains = []`
  comes back absent and Terraform reports an inconsistent result after
  apply.

<!-- schema generated by tfplugindocs -->
## Schema

### Optional

- `config` (String) `config` as the protojson encoding of IssuerConfig.
- `domain_id` (String, Deprecated) **Deprecated** (kit#911): use `authwise_issuer_domain_binding`. On create, the domain (`d-…`) the issuer's first binding is made on, at `path`; optional, since an issuer may exist with no binding. It keeps the value it was created with; `bindings` shows where the issuer answers now. Changing a configured value replaces the issuer.
- `labels` (Map of String)
- `path` (String, Deprecated) **Deprecated** (kit#911): use `authwise_issuer_domain_binding`. On create, the first binding's path: `""` (or unset) for the domain's root, else a path such as `/customers` (see `authwise_issuer_domain_binding.path`). It keeps the value it was created with. Changing a configured value replaces the issuer.
- `status` (String)
- `tenant_id` (String) Parent identifier `tenant_id`; overrides the provider default, and reads back from the name. Changing a configured one replaces the resource.

### Read-Only

- `account_audience_id` (String) The issuer's account audience (`a-…`), named `urn:authwise:account`: a built-in audience kit creates with the issuer and deletes with it (kit#1069). It holds only the account page's client, so a token from the account page names it and no product's audience. It shows in `authwise_audiences`; it is kit's, so it is not managed here.
- `account_client_id` (String) The account page's client (`c-…`): the public PKCE client the issuer's account page signs in with. kit creates it with the issuer, in the issuer's account audience, and deletes it with the issuer (kit#1069).
- `bindings` (Attributes List) (see [below for nested schema](#nestedatt--bindings))
- `domain_name` (String) The hostname of the issuer's first binding; empty when it has none.
- `issuer_id` (String) Server-assigned resource id — the last segment of `name`, and what other resources' `*_id` attributes take.
- `name` (String) Full resource name; serves as the Terraform ID.
- `preferred_binding_id` (String) The binding (`idb-…`) kit builds the links it mails on: the invitation accept, the password reset, the address verification. Empty means the issuer's first binding. Written by `authwise_issuer_preferred_binding`, since a binding names its issuer and the issuer naming the binding back would be a cycle.
- `preferred_domain_id` (String) **Deprecated** (kit#911) for `preferred_binding_id`, which is what kit builds mailed links on. This reads back the domain kit#857 stored, for one more release.

<a id="nestedatt--bindings"></a>
### Nested Schema for `bindings`

Optional:

- `created_at` (String)
- `domain_id` (String)
- `hostname` (String)
- `issuer_id` (String)
- `name` (String)
- `path` (String)
- `routable` (Boolean)
- `url` (String)

## Import

```shell
# Import by full resource name.
terraform import authwise_issuer.example tenants/t-01/issuers/i-01
```
