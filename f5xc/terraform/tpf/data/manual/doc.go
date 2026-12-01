//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

// Package manual contains handwritten Terraform Plugin Framework data sources
// for F5 Distributed Cloud (F5 XC) endpoints that cannot be generated from
// standard CRUD protobuf definitions.
//
// Why: Certain F5 XC platform capabilities (such as querying operational CE site
// state or downloading Bot Defense mobile base configuration files under a
// bot_endpoint_policy) use non-standard endpoints or schemas that do not map to
// auto-generated CRUD data sources.
//
// What it provides:
//   - DataSourceF5XCSiteState for retrieving operational Customer Edge site state
//   - DataSourceF5XCMobileBaseConfig for downloading mobile SDK base configuration files
package manual
