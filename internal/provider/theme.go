package provider

import (
	"context"
	"encoding/base64"

	"git.authwise.com/authwise/terraform-provider-authwise/internal/generated"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

const themeTypeName = "authwise_theme"

const stylesheetDescription = "The theme's CSS as a Go template, **base64-encoded**: `base64encode(local.center.starter.stylesheet)`, or `filebase64(\"theme.css\")`. " +
	"kit serves the sign-in pages without the theme's colours when it is plain CSS, so a value that is not base64 is refused at plan. " +
	"The value is sent and read back as written. Only this attribute is encoded, not the two schemas."

// themeResource is the generated theme with stylesheet described and
// checked (kit#1249): kit stores any string there and decodes it only when
// it renders a page. Every other method forwards.
type themeResource struct {
	inner resource.Resource
}

var (
	_ resource.ResourceWithConfigure   = &themeResource{}
	_ resource.ResourceWithImportState = &themeResource{}
)

func newThemeResource() resource.Resource {
	return &themeResource{inner: generated.NewThemeResource()}
}

func (r *themeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	r.inner.Metadata(ctx, req, resp)
}

func (r *themeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	r.inner.Schema(ctx, req, resp)
	if a, ok := resp.Schema.Attributes["stylesheet"].(schema.StringAttribute); ok {
		a.MarkdownDescription = stylesheetDescription
		a.Validators = append(a.Validators, base64Validator{})
		resp.Schema.Attributes["stylesheet"] = a
	}
}

func (r *themeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if inner, ok := r.inner.(resource.ResourceWithConfigure); ok {
		inner.Configure(ctx, req, resp)
	}
}

func (r *themeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	r.inner.Create(ctx, req, resp)
}

func (r *themeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	r.inner.Read(ctx, req, resp)
}

func (r *themeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	r.inner.Update(ctx, req, resp)
}

func (r *themeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	r.inner.Delete(ctx, req, resp)
}

func (r *themeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if inner, ok := r.inner.(resource.ResourceWithImportState); ok {
		inner.ImportState(ctx, req, resp)
	}
}

// base64Validator refuses what kit's own decoder refuses: standard base64,
// padded, line breaks allowed.
type base64Validator struct{}

func (base64Validator) Description(context.Context) string {
	return "must be base64, e.g. from base64encode"
}

func (v base64Validator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (base64Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := base64.StdEncoding.DecodeString(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "not base64",
			"stylesheet must be the CSS template encoded as standard base64, and it is not ("+err.Error()+"). If it is plain CSS, wrap it: base64encode(...), or filebase64(\"theme.css\") for a file.")
	}
}
