# Every login goes to one realm.
data "authwise_issuer_config" "this" {
  access_token_expire_seconds = 900

  single_realm_provider_selector = {
    realm_name = authwise_realm.employees.name
  }

  cors = {
    allowed_origins = ["https://app.example.com"]
  }
}

resource "authwise_domain" "this" {
  hostname = "login.example.com"
}

resource "authwise_issuer" "this" {
  config = data.authwise_issuer_config.this.json
}

resource "authwise_issuer_domain_binding" "this" {
  issuer_id = authwise_issuer.this.issuer_id
  domain_id = authwise_domain.this.domain_id
}

# An issuer that accepts Claude's client ID metadata documents: a client_id
# that is an https URL on claude.ai is fetched and registered, any other host
# is refused. To accept a document from any https host instead, the
# deliberate open setting, leave trusted_domains out and set
# allow_any_host = true.
data "authwise_issuer_config" "mcp" {
  cimd = {
    enabled         = true
    trusted_domains = ["claude.ai"]
  }
}

# Its own host: one host and path serve one issuer.
resource "authwise_domain" "mcp" {
  hostname = "mcp.example.com"
}

resource "authwise_issuer" "mcp" {
  config = data.authwise_issuer_config.mcp.json
}

resource "authwise_issuer_domain_binding" "mcp" {
  issuer_id = authwise_issuer.mcp.issuer_id
  domain_id = authwise_domain.mcp.domain_id
}

# Moving one application to ES256 (PQ3), in applies at least five minutes
# apart. First, make sure the application and every API that validates its
# audience's tokens accept ES256.
#
# 1. Add ES256 behind RS256. RS256 stays the default for every other token.
#    kit creates the ES256 keys and publishes them in the issuer's JWKS.
data "authwise_issuer_config" "signing" {
  signing_algorithms = ["RS256", "ES256"]
}

resource "authwise_issuer" "signing" {
  config = data.authwise_issuer_config.signing.json
}

# 2. Five minutes or more after step 1, move one audience's access tokens
#    and one application's ID tokens. Sooner, kit refuses and says when.
data "authwise_audience_config" "orders" {
  access_token_signing_alg = "ES256"
}

resource "authwise_audience" "orders" {
  issuer_id    = authwise_issuer.signing.issuer_id
  display_name = "https://orders.example.com"
  config       = data.authwise_audience_config.orders.json
}

data "authwise_interactive_client_config" "orders" {
  allowed_redirect_uris        = ["https://orders.example.com/callback"]
  id_token_signed_response_alg = "ES256"
}

resource "authwise_application" "orders" {
  issuer_id    = authwise_issuer.signing.issuer_id
  display_name = "Orders"
  audience_id  = authwise_audience.orders.audience_id
  grant_types  = ["authorization_code", "refresh_token"]
  config       = data.authwise_interactive_client_config.orders.any
}

# To go back, unset the two choices and apply, then take ES256 off the list.
# kit refuses to drop an algorithm an audience or application still names.
