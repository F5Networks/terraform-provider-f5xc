# Basic Example: Download Bot Defense Mobile SDK base configuration from a bot_endpoint_policy

data "f5xc_mobile_base_config" "example" {
  namespace           = "non-zt-ent"
  bot_endpoint_policy = "endpoint-mobile-4-23-5"
  version             = "v1"
  index               = 1
}

output "mobile_base_config_filename" {
  value = data.f5xc_mobile_base_config.example.name
}

output "mobile_base_config_content" {
  value = base64decode(data.f5xc_mobile_base_config.example.content)
}
