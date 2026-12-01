//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

package manual

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/client"
	"gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/utils"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = &DataSourceF5XCMobileBaseConfig{}
	_ datasource.DataSourceWithConfigure = &DataSourceF5XCMobileBaseConfig{}
)

// DataSourceF5XCMobileBaseConfig implements the manual data source for downloading
// Bot Defense Mobile SDK base configuration files from a bot_endpoint_policy.
type DataSourceF5XCMobileBaseConfig struct {
	client *client.APIClient
}

// DataSourceF5XCMobileBaseConfigModel maps the data source schema data to Go types.
type DataSourceF5XCMobileBaseConfigModel struct {
	Namespace         types.String   `tfsdk:"namespace"`
	BotEndpointPolicy types.String   `tfsdk:"bot_endpoint_policy"`
	Version           types.String   `tfsdk:"version"`
	Index             types.Int64    `tfsdk:"index"`
	Id                types.String   `tfsdk:"id"`
	Name              types.String   `tfsdk:"name"`
	Content           types.String   `tfsdk:"content"`
	Timeouts          timeouts.Value `tfsdk:"timeouts"`
}

// mobileBaseConfigResponse represents the JSON payload returned by the Bot Defense
// mobile base configuration download endpoint.
type mobileBaseConfigResponse struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// NewDataSourceF5XCMobileBaseConfig returns a new instance of DataSourceF5XCMobileBaseConfig.
//
// Why: Factory constructor required by the Terraform Plugin Framework to register
// the manual mobile_base_config data source on the provider.
//
// How: Allocates and returns a pointer to an empty DataSourceF5XCMobileBaseConfig struct.
//
// Parameters:
//   - none
//
// Returns:
//   - datasource.DataSource: the data source implementation
//
// Example:
//
//	ds := NewDataSourceF5XCMobileBaseConfig()
func NewDataSourceF5XCMobileBaseConfig() datasource.DataSource {
	return &DataSourceF5XCMobileBaseConfig{}
}

// Metadata sets the provider-prefixed data source type name.
//
// Why: Informs Terraform core of the data source type name used in HCL configurations.
//
// How: Combines request.ProviderTypeName with "_mobile_base_config".
//
// Parameters:
//   - ctx: context for cancellation and tracing
//   - request: metadata request from the framework
//   - response: metadata response to populate with TypeName
//
// Returns:
//   - none
//
// Example:
//
//	d.Metadata(ctx, req, resp) // sets resp.TypeName = "f5xc_mobile_base_config"
func (d *DataSourceF5XCMobileBaseConfig) Metadata(_ context.Context, request datasource.MetadataRequest, response *datasource.MetadataResponse) {
	response.TypeName = request.ProviderTypeName + "_mobile_base_config"
}

// Schema defines the schema attributes for the mobile_base_config data source.
//
// Why: Declares all required lookup parameters and computed download attributes so
// Terraform can validate HCL input and construct the data source state model.
//
// How: Builds a schema.Schema with required addressing fields (namespace,
// bot_endpoint_policy, version, index), computed output fields (id, name, content),
// and optional read timeouts.
//
// Parameters:
//   - ctx: context for cancellation and tracing
//   - request: schema request from the framework
//   - response: schema response to populate
//
// Returns:
//   - none
//
// Example:
//
//	d.Schema(ctx, req, resp)
func (d *DataSourceF5XCMobileBaseConfig) Schema(ctx context.Context, _ datasource.SchemaRequest, response *datasource.SchemaResponse) {
	response.Schema = schema.Schema{
		Description: "Data source for downloading a Bot Defense Mobile SDK base configuration file from an existing bot_endpoint_policy.",
		MarkdownDescription: "Data source for downloading a Bot Defense Mobile SDK base configuration file from an existing `bot_endpoint_policy`. " +
			"Mobile base configurations are download-only sub-resources of `bot_endpoint_policy` (no standalone create, update, or delete API is supported).",
		Attributes: map[string]schema.Attribute{
			"namespace": schema.StringAttribute{
				Description:         "Namespace containing the bot_endpoint_policy.",
				MarkdownDescription: "Namespace containing the `bot_endpoint_policy`.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"bot_endpoint_policy": schema.StringAttribute{
				Description:         "Name of the bot_endpoint_policy that owns the mobile base configuration.",
				MarkdownDescription: "Name of the `bot_endpoint_policy` that owns the mobile base configuration.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"version": schema.StringAttribute{
				Description:         "Version identifier of the bot_endpoint_policy (for example, v1).",
				MarkdownDescription: "Version identifier of the `bot_endpoint_policy` (for example, `v1`).",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"index": schema.Int64Attribute{
				Description:         "1-based index of the mobile base configuration within the bot_endpoint_policy version.",
				MarkdownDescription: "1-based index of the mobile base configuration within the `bot_endpoint_policy` version (must be `>= 1`).",
				Required:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"id": schema.StringAttribute{
				Description:         "Unique identifier formatted as '<namespace>/<bot_endpoint_policy>/<version>/<index>'.",
				MarkdownDescription: "Unique identifier formatted as `<namespace>/<bot_endpoint_policy>/<version>/<index>`.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				Description:         "Filename of the downloaded mobile base configuration returned by F5 XC.",
				MarkdownDescription: "Filename of the downloaded mobile base configuration returned by F5 XC (for example, `base_config_endpoint-mobile-4-23-5_v1.0_android.json`).",
				Computed:            true,
			},
			"content": schema.StringAttribute{
				Description:         "Base64-encoded content of the downloaded mobile base configuration file.",
				MarkdownDescription: "Base64-encoded content of the downloaded mobile base configuration file. Use Terraform's `base64decode()` function to inspect or write the decoded JSON.",
				Computed:            true,
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{
				Read: true,
			}),
		},
	}
}

// Configure supplies the API client from provider data.
//
// Why: Provides access to the authenticated REST client configured at the provider level.
//
// How: Type-asserts request.ProviderData to *client.APIClient and stores it on the struct.
//
// Parameters:
//   - ctx: context for cancellation and tracing
//   - request: configure request from the framework
//   - response: configure response to populate diagnostics
//
// Returns:
//   - none
//
// Example:
//
//	d.Configure(ctx, req, resp)
func (d *DataSourceF5XCMobileBaseConfig) Configure(_ context.Context, request datasource.ConfigureRequest, response *datasource.ConfigureResponse) {
	if request.ProviderData == nil {
		return
	}

	apiClient, ok := request.ProviderData.(*client.APIClient)
	if !ok {
		response.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *client.APIClient, got: %T. Please report this issue to provider developers.", request.ProviderData),
		)
		return
	}

	d.client = apiClient
}

// buildMobileBaseConfigURL constructs the Bot Defense mobile base configuration download URL.
//
// Why: Ensures the base URL includes the /api prefix exactly once and escapes path
// segments safely so user-supplied values cannot corrupt the request path.
//
// How: Trims trailing slashes from baseURL, appends /api if absent, URL-escapes
// namespace, policy, and version, and formats the download sub-resource path.
//
// Parameters:
//   - baseURL: provider-configured API base URL (e.g., "https://tenant.console.ves.volterra.io/api")
//   - namespace: F5 XC namespace name
//   - policy: bot_endpoint_policy name
//   - version: bot_endpoint_policy version string (e.g., "v1")
//   - index: 1-based mobile base config index
//
// Returns:
//   - string: full download URL ready for an HTTP GET request
//
// Example:
//
//	u := buildMobileBaseConfigURL("https://example.console.ves.volterra.io/api", "non-zt-ent", "endpoint-mobile-4-23-5", "v1", 1)
func buildMobileBaseConfigURL(baseURL, namespace, policy, version string, index int64) string {
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if !strings.HasSuffix(trimmed, "/api") {
		trimmed += "/api"
	}

	return fmt.Sprintf(
		"%s/shape/bot/namespaces/%s/bot_endpoint_policy/%s/versions/%s/mobile_base_config/%d",
		trimmed,
		url.PathEscape(namespace),
		url.PathEscape(policy),
		url.PathEscape(version),
		index,
	)
}

// Read downloads the Bot Defense mobile base configuration file and populates Terraform state.
//
// Why: Fulfills Terraform data source read operations by calling the working
// Bot Defense download endpoint under bot_endpoint_policy.
//
// How: Reads configuration inputs, verifies that RestClient is initialized, applies
// the read timeout, executes an HTTP GET request, unmarshals the JSON response
// containing name and base64-encoded content, and writes the computed attributes to state.
//
// Parameters:
//   - ctx: context for cancellation and tracing
//   - request: read request containing HCL configuration
//   - response: read response to populate with state and diagnostics
//
// Returns:
//   - none
//
// Example:
//
//	d.Read(ctx, req, resp)
func (d *DataSourceF5XCMobileBaseConfig) Read(ctx context.Context, request datasource.ReadRequest, response *datasource.ReadResponse) {
	var data DataSourceF5XCMobileBaseConfigModel

	response.Diagnostics.Append(request.Config.Get(ctx, &data)...)
	if response.Diagnostics.HasError() {
		return
	}

	if d.client == nil || d.client.RestClient == nil {
		response.Diagnostics.AddError(
			"Client Error",
			"REST client is not configured for f5xc_mobile_base_config. Configure provider authentication using api_token or api_p12_file.",
		)
		return
	}

	readTimeout, diags := data.Timeouts.Read(ctx, 5*time.Minute)
	response.Diagnostics.Append(diags...)
	if response.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	namespace := data.Namespace.ValueString()
	policy := data.BotEndpointPolicy.ValueString()
	version := data.Version.ValueString()
	index := data.Index.ValueInt64()

	downloadURL := buildMobileBaseConfigURL(d.client.RestClient.URL, namespace, policy, version, index)
	tflog.Debug(ctx, fmt.Sprintf("Downloading mobile base config from %s", downloadURL))

	respBody, err := d.client.RestClient.Execute(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		response.Diagnostics.AddError("Client Error", utils.SanitizeAPIError(ctx, "read", "mobile_base_config", err))
		return
	}

	var parsed mobileBaseConfigResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		response.Diagnostics.AddError(
			"Parsing Error",
			fmt.Sprintf("Unable to parse mobile_base_config download response: %s", err.Error()),
		)
		return
	}

	if parsed.Name == "" && parsed.Content == "" {
		response.Diagnostics.AddError(
			"Parsing Error",
			fmt.Sprintf("Empty mobile_base_config response for %s/%s/%s/%d", namespace, policy, version, index),
		)
		return
	}

	data.Id = types.StringValue(fmt.Sprintf("%s/%s/%s/%d", namespace, policy, version, index))
	data.Name = types.StringValue(parsed.Name)
	data.Content = types.StringValue(parsed.Content)

	response.Diagnostics.Append(response.State.Set(ctx, &data)...)
}
