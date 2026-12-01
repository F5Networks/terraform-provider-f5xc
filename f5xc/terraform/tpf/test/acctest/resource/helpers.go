// Copyright (c) 2026 F5, Inc. All rights reserved.

//go:build acceptance

package resource

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	acctest "gopkg.volterra.us/terraform-provider-f5xc/f5xc/terraform/tpf/test/acctest"
)

type cloudLinkAWSProfile struct {
	CredName        string
	ConnectionID    string
	AmazonAddress   string
	CustomerAddress string
	Region          string
	CustomASN       int
	Vlan            int
}

func testAccRunSuffix(t *testing.T) string {
	t.Helper()

	// In live mode, add a time-based suffix so repeated local runs do not collide
	// with resources that are still deleting. VCR modes must stay deterministic.
	if strings.TrimSpace(os.Getenv("VCR_MODE")) == "" {
		return fmt.Sprintf("%s-%d", acctest.RandString(t, 6), time.Now().UnixNano()%1000000)
	}

	return acctest.RandString(t, 8)
}

func testAccIsCRTTenant() bool {
	return strings.Contains(strings.ToLower(os.Getenv("F5XCProvider_URL")), ".crt.volterra.us")
}

// blindFoldKeyB64 returns the validated single-base64-encoded blindfold key blob
// for the target tenant identified by F5XC_BLINDFOLD_SECRET, F5XC_BLINDFOLD_KEY_B64,
// or F5XCProvider_URL.
//
// Why: F5 XC validates blindfold private keys synchronously during certificate
// creation. Passing a double-base64-encoded CI variable or malformed blob causes
// an opaque HTTP 500 from the backend; validating the envelope header up front
// surfaces misconfigurations immediately.
//
// How: Checks F5XC_BLINDFOLD_SECRET first, then F5XC_BLINDFOLD_KEY_B64, and
// normalizes/validates the value via normalizeBlindfoldKeyB64. Otherwise selects
// the built-in tenant fixture based on F5XCProvider_URL:
//
//	playground.staging.volterra.us → testBlindFoldKeyB64Staging
//	customer1.crt.volterra.us      → testBlindFoldKeyB64Crt
//
// Parameters:
//   - t: active Go test or benchmark handle used for fatal/skip reporting.
//
// Returns:
//   - string: single-base64-encoded blindfold payload without a "string:///" prefix.
//
// Example:
//
//	location := "string:///" + blindFoldKeyB64(t)
func blindFoldKeyB64(t testing.TB) string {
	t.Helper()

	if envName, v := firstNonEmptyEnvWithName("F5XC_BLINDFOLD_SECRET", "F5XC_BLINDFOLD_KEY_B64"); v != "" {
		normalized, err := normalizeBlindfoldKeyB64(v)
		if err != nil {
			t.Fatalf("blindFoldKeyB64: invalid %s: %v", envName, err)
		}
		return normalized
	}

	u := os.Getenv("F5XCProvider_URL")
	switch {
	case strings.Contains(u, "playground.staging.volterra.us"):
		return testBlindFoldKeyB64Staging
	case strings.Contains(u, "customer1.crt.volterra.us"):
		return testBlindFoldKeyB64Crt
	default:
		t.Skipf("blindFoldKeyB64: no blindfold key configured for URL %q — set F5XC_BLINDFOLD_SECRET or F5XC_BLINDFOLD_KEY_B64, or add an entry to helpers.go", u)
		return ""
	}
}

// testCertAndClearKeyB64 returns a matching (certificate, clear private key) pair
// as single-base64-encoded PEM strings without a "string:///" prefix.
//
// Why: F5 XC validates that certificate_url matches private_key on certificate
// creation. Pairing F5XC_PEM_CERT with F5XC_PEM_KEY when both are provided (and
// otherwise falling back to the built-in matched TestCertB64/TestKeyB64 pair)
// guarantees the public and private keys always match.
//
// How: Looks up F5XC_PEM_CERT / F5XC_PEM_CERT_FILE and F5XC_PEM_KEY / F5XC_PEM_KEY_FILE.
// When both are set, normalizes each value via normalizePEMB64; otherwise returns
// (TestCertB64, TestKeyB64).
//
// Parameters:
//   - t: active Go test or benchmark handle used for fatal reporting on invalid inputs.
//
// Returns:
//   - string: single-base64-encoded PEM certificate without "string:///".
//   - string: single-base64-encoded matching PEM private key without "string:///".
//
// Example:
//
//	certB64, keyB64 := testCertAndClearKeyB64(t)
func testCertAndClearKeyB64(t testing.TB) (string, string) {
	t.Helper()

	certEnv, certVal := firstNonEmptyEnvWithName("F5XC_PEM_CERT", "F5XC_PEM_CERT_FILE")
	keyEnv, keyVal := firstNonEmptyEnvWithName("F5XC_PEM_KEY", "F5XC_PEM_KEY_FILE")
	if certVal != "" && keyVal != "" {
		certB64, err := normalizePEMB64(certVal)
		if err != nil {
			t.Fatalf("testCertAndClearKeyB64: invalid %s: %v", certEnv, err)
		}
		keyB64, err := normalizePEMB64(keyVal)
		if err != nil {
			t.Fatalf("testCertAndClearKeyB64: invalid %s: %v", keyEnv, err)
		}
		return certB64, keyB64
	}

	return TestCertB64, TestKeyB64
}

// testCertAndBlindfoldKeyB64 returns a matching (certificate, blindfold private key)
// pair as single-base64-encoded strings without a "string:///" prefix.
//
// Why: F5 XC decrypts blindfold_secret_info.location during certificate creation and
// verifies that the decrypted private key matches certificate_url. When a user
// supplies F5XC_PEM_CERT alongside F5XC_BLINDFOLD_SECRET (the blindfolded form of
// F5XC_PEM_KEY) or F5XC_BLINDFOLD_KEY_B64, both must be paired together instead of
// mixing the hardcoded TestCertB64 with a custom blindfold key.
//
// How: When both a PEM cert env var (F5XC_PEM_CERT or F5XC_PEM_CERT_FILE) and a
// blindfold env var (F5XC_BLINDFOLD_SECRET or F5XC_BLINDFOLD_KEY_B64) are set,
// normalizes and returns both. Otherwise falls back to (TestCertB64, blindFoldKeyB64(t)).
//
// Parameters:
//   - t: active Go test or benchmark handle used for fatal/skip reporting.
//
// Returns:
//   - string: single-base64-encoded PEM certificate without "string:///".
//   - string: single-base64-encoded blindfold private key payload without "string:///".
//
// Example:
//
//	certB64, blindfoldB64 := testCertAndBlindfoldKeyB64(t)
func testCertAndBlindfoldKeyB64(t testing.TB) (string, string) {
	t.Helper()

	certEnv, certVal := firstNonEmptyEnvWithName("F5XC_PEM_CERT", "F5XC_PEM_CERT_FILE")
	secretEnv, secretVal := firstNonEmptyEnvWithName("F5XC_BLINDFOLD_SECRET", "F5XC_BLINDFOLD_KEY_B64")
	if certVal != "" && secretVal != "" {
		certB64, err := normalizePEMB64(certVal)
		if err != nil {
			t.Fatalf("testCertAndBlindfoldKeyB64: invalid %s: %v", certEnv, err)
		}
		blindfoldB64, err := normalizeBlindfoldKeyB64(secretVal)
		if err != nil {
			t.Fatalf("testCertAndBlindfoldKeyB64: invalid %s: %v", secretEnv, err)
		}
		return certB64, blindfoldB64
	}

	return TestCertB64, blindFoldKeyB64(t)
}

// firstNonEmptyEnvWithName returns the name and trimmed value of the first
// non-empty environment variable from keys.
//
// Why: Keeps fallback ordering across multiple environment variable aliases
// consistent while preserving the exact variable name for error messages.
//
// How: Iterates keys in order, trims surrounding whitespace from os.Getenv(k),
// and returns the first non-empty match.
//
// Parameters:
//   - keys: ordered list of environment variable names to check.
//
// Returns:
//   - string: matched environment variable name, or "" if none is set.
//   - string: trimmed value of the matched environment variable, or "".
//
// Example:
//
//	name, val := firstNonEmptyEnvWithName("F5XC_PEM_CERT", "F5XC_PEM_CERT_FILE")
func firstNonEmptyEnvWithName(keys ...string) (string, string) {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return k, v
		}
	}
	return "", ""
}

// normalizePEMB64 converts a PEM certificate or key input (raw PEM text, file path,
// single-base64 PEM, or "string:///" URI) into a single-base64-encoded PEM string.
//
// Why: Allows F5XC_PEM_CERT and F5XC_PEM_KEY to be supplied in any format used
// across omnigen, run-tftest.sh, and local shells while catching malformed or
// double-base64-encoded values before hitting the F5 XC API.
//
// How: Trims whitespace, strips an optional "string:///" prefix, loads file contents
// if the value refers to an existing file (with optional "file://" prefix), encodes
// raw PEM text once, or validates an existing base64 payload decodes to PEM text.
//
// Parameters:
//   - raw: raw PEM string, file path, base64 payload, or "string:///" URI.
//
// Returns:
//   - string: single-base64-encoded PEM content without "string:///".
//   - error: non-nil when raw is empty, double-base64-encoded, or not valid PEM data.
//
// Example:
//
//	b64, err := normalizePEMB64(os.Getenv("F5XC_PEM_CERT"))
func normalizePEMB64(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	hadStringPrefix := strings.HasPrefix(cleaned, "string:///")
	cleaned = strings.TrimPrefix(cleaned, "string:///")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return "", fmt.Errorf("value is empty")
	}

	if !hadStringPrefix && !strings.Contains(cleaned, "-----BEGIN") {
		filePath := strings.TrimPrefix(cleaned, "file://")
		if fileBytes, err := os.ReadFile(filePath); err == nil {
			cleaned = strings.TrimSpace(string(fileBytes))
			if cleaned == "" {
				return "", fmt.Errorf("file %q is empty", filePath)
			}
		}
	}

	if strings.Contains(cleaned, "-----BEGIN") {
		return base64.StdEncoding.EncodeToString([]byte(cleaned)), nil
	}

	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return "", fmt.Errorf("value is neither PEM text nor valid base64: %w", err)
	}
	if strings.Contains(string(decoded), "-----BEGIN") {
		return cleaned, nil
	}

	innerCandidate := strings.TrimSpace(string(decoded))
	if inner, innerErr := base64.StdEncoding.DecodeString(innerCandidate); innerErr == nil && strings.Contains(string(inner), "-----BEGIN") {
		return "", fmt.Errorf("value appears to be double-base64 encoded PEM; provide raw PEM text or single-base64 PEM")
	}

	return "", fmt.Errorf("decoded bytes do not contain a PEM header (expected \"-----BEGIN\")")
}

// normalizeBlindfoldKeyB64 strips an optional "string:///" prefix and validates
// that raw is a single-base64-encoded F5 XC blindfold envelope.
//
// Why: CI variables named *_B64 are frequently base64-encoded a second time by
// mistake even though blindfold output is already base64-encoded, or copied
// verbatim with a leading "string:///" URI prefix.
//
// How: Trims whitespace, strips a leading "string:///" prefix, decodes raw once
// using standard base64, and checks for the binary blindfold envelope header
// via hasBlindfoldEnvelopeHeader. If the first decode fails the header check
// but a second base64 decode succeeds with a valid header, it reports a clear
// double-encoding error.
//
// Parameters:
//   - raw: raw blindfold value from F5XC_BLINDFOLD_KEY_B64.
//
// Returns:
//   - string: validated single-base64-encoded blindfold payload without "string:///".
//   - error: non-nil when raw is empty, invalid base64, double-base64-encoded, or
//     does not decode to an F5 XC blindfold binary envelope.
//
// Example:
//
//	payload, err := normalizeBlindfoldKeyB64("string:///AAAACWN1c3RvbWVyMQ...")
func normalizeBlindfoldKeyB64(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.TrimPrefix(cleaned, "string:///")
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return "", fmt.Errorf("value is empty")
	}

	decoded, err := base64.StdEncoding.DecodeString(cleaned)
	if err != nil {
		return "", fmt.Errorf("failed to base64-decode value: %w", err)
	}

	if hasBlindfoldEnvelopeHeader(decoded) {
		return cleaned, nil
	}

	innerCandidate := strings.TrimSpace(string(decoded))
	if inner, innerErr := base64.StdEncoding.DecodeString(innerCandidate); innerErr == nil && hasBlindfoldEnvelopeHeader(inner) {
		return "", fmt.Errorf("value appears to be double-base64 encoded (decodes to another base64 blindfold envelope); base64-decode F5XC_BLINDFOLD_KEY_B64 once so it starts with \"AAAA\"")
	}

	return "", fmt.Errorf("decoded bytes do not start with a valid F5 XC blindfold envelope header (expected version 0x0000 and printable tenant identifier)")
}

// hasBlindfoldEnvelopeHeader reports whether raw starts with the binary F5 XC
// blindfold envelope prefix: [u16 version=0][u16 tenant_len][ascii tenant].
//
// Why: Distinguishes genuine decoded blindfold binary bundles from arbitrary
// strings or double-base64-encoded ASCII text without needing decryption keys.
//
// How: Verifies raw has at least 4 header bytes, version equals 0, tenant_len
// is positive and within bounds, and every tenant byte is printable ASCII.
//
// Parameters:
//   - raw: base64-decoded candidate blindfold bundle bytes.
//
// Returns:
//   - bool: true when raw matches the expected F5 XC blindfold header layout.
func hasBlindfoldEnvelopeHeader(raw []byte) bool {
	if len(raw) < 4 {
		return false
	}

	version := binary.BigEndian.Uint16(raw[0:2])
	if version != 0 {
		return false
	}

	tenantLen := int(binary.BigEndian.Uint16(raw[2:4]))
	if tenantLen == 0 || 4+tenantLen > len(raw) {
		return false
	}

	for _, b := range raw[4 : 4+tenantLen] {
		if b < 0x20 || b > 0x7e {
			return false
		}
	}

	return true
}

// defaultCloudLinkAWSProfile returns the default pre-existing AWS Direct Connect
// profile used by cloud_link acceptance tests for known tenants.
//
// Mapping:
//
//	customer1.crt.volterra.us -> orch-test-user-site-views-aws-vpc-dc-new + ves-cloudlink-crt-1-2
func defaultCloudLinkAWSProfile(t testing.TB) cloudLinkAWSProfile {
	t.Helper()

	u := os.Getenv("F5XCProvider_URL")
	switch {
	case strings.Contains(u, "customer1.crt.volterra.us"):
		return cloudLinkAWSProfile{
			CredName:        "orch-test-user-site-views-aws-vpc-dc-new",
			ConnectionID:    "dxcon-fgjqgra5",
			AmazonAddress:   "84.54.63.4/31",
			CustomerAddress: "84.54.63.5/31",
			Region:          "ap-southeast-1",
			CustomASN:       4293918901,
			Vlan:            354,
		}
	default:
		t.Skipf("defaultCloudLinkAWSProfile: no default AWS cloud_link profile configured for URL %q — set F5XC_CLOUD_LINK_AWS_CRED_NAME if only the credential differs, otherwise add a tenant mapping in helpers.go", u)
		return cloudLinkAWSProfile{}
	}
}

// defaultInfraprotectApprovedASNRef returns the default pre-approved ASN
// reference used by infraprotect_asn_prefix acceptance tests for known tenants.
func defaultInfraprotectApprovedASNRef(t testing.TB) string {
	t.Helper()

	if v := strings.TrimSpace(os.Getenv("F5XC_INFRAPROTECT_APPROVED_ASN_NAME")); v != "" {
		return v
	}

	u := os.Getenv("F5XCProvider_URL")
	return defaultInfraprotectApprovedASNRefName(u)
}

// defaultInfraprotectApprovedASNRefName returns the default pre-approved ASN
// name for a given tenant URL used by infraprotect_asn_prefix acceptance tests.
func defaultInfraprotectApprovedASNRefName(url string) string {
	switch {
	case strings.Contains(url, "customer1.crt.volterra.us"):
		return "rr-asn"
	default:
		return ""
	}
}

func testAccSensitivePlanChecks(resourceAddress string, attributePath tfjsonpath.Path) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectSensitiveValue(resourceAddress, attributePath),
		},
	}
}
