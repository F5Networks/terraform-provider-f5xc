//
// Copyright (c) 2026 F5, Inc. All rights reserved.
//

//go:build acceptance

package resource

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNormalizeBlindfoldKeyB64 verifies blindfold key normalization and
// double-encoding detection for F5XC_BLINDFOLD_KEY_B64 inputs.
//
// Why: Guards against double-base64-encoded CI variables and accidental
// "string:///" prefixes that previously caused opaque HTTP 500 errors on
// f5xc_certificate creation.
//
// How: Exercises normalizeBlindfoldKeyB64 across built-in tenant fixtures,
// synthetic envelopes, double-encoded values, malformed base64, and non-envelope
// payloads.
//
// Parameters:
//   - t: standard Go test handle.
func TestNormalizeBlindfoldKeyB64(t *testing.T) {
	syntheticValid := buildSyntheticBlindfoldB64("example-tenant-12345678")
	doubleEncoded := base64.StdEncoding.EncodeToString([]byte(syntheticValid))

	t.Run("accepts-crt-fixture", func(t *testing.T) {
		got, err := normalizeBlindfoldKeyB64(testBlindFoldKeyB64Crt)
		require.NoError(t, err)
		assert.Equal(t, testBlindFoldKeyB64Crt, got)
	})

	t.Run("accepts-staging-fixture", func(t *testing.T) {
		got, err := normalizeBlindfoldKeyB64(testBlindFoldKeyB64Staging)
		require.NoError(t, err)
		assert.Equal(t, testBlindFoldKeyB64Staging, got)
	})

	t.Run("strips-string-uri-prefix-and-whitespace", func(t *testing.T) {
		got, err := normalizeBlindfoldKeyB64("  string:///" + syntheticValid + "\n")
		require.NoError(t, err)
		assert.Equal(t, syntheticValid, got)
	})

	t.Run("rejects-double-base64-encoded-value", func(t *testing.T) {
		_, err := normalizeBlindfoldKeyB64(doubleEncoded)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "double-base64 encoded")
	})

	t.Run("rejects-invalid-base64", func(t *testing.T) {
		_, err := normalizeBlindfoldKeyB64("not-valid-base64!!!")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "failed to base64-decode")
	})

	t.Run("rejects-non-envelope-payload", func(t *testing.T) {
		nonEnvelope := base64.StdEncoding.EncodeToString([]byte("plain-text-secret"))
		_, err := normalizeBlindfoldKeyB64(nonEnvelope)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "valid F5 XC blindfold envelope header")
	})

	t.Run("rejects-empty-or-prefix-only", func(t *testing.T) {
		_, err := normalizeBlindfoldKeyB64("string:///   ")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "empty")
	})
}

// TestBlindFoldKeyB64EnvOverride verifies that blindFoldKeyB64 reads and
// normalizes F5XC_BLINDFOLD_KEY_B64 when set.
//
// Why: Ensures acceptance tests pick up a sanitized single-base64 payload even
// if the environment variable includes a "string:///" prefix.
//
// How: Sets F5XC_BLINDFOLD_KEY_B64 to a prefixed synthetic blindfold blob via
// t.Setenv and checks the returned payload.
//
// Parameters:
//   - t: standard Go test handle.
func TestBlindFoldKeyB64EnvOverride(t *testing.T) {
	syntheticValid := buildSyntheticBlindfoldB64("example-tenant-12345678")

	t.Run("f5xc-blindfold-key-b64-fallback", func(t *testing.T) {
		t.Setenv("F5XC_BLINDFOLD_SECRET", "")
		t.Setenv("F5XC_BLINDFOLD_KEY_B64", "string:///"+syntheticValid)

		assert.Equal(t, syntheticValid, blindFoldKeyB64(t))
	})

	t.Run("f5xc-blindfold-secret-takes-precedence", func(t *testing.T) {
		primary := buildSyntheticBlindfoldB64("primary-tenant-12345678")
		t.Setenv("F5XC_BLINDFOLD_SECRET", "string:///"+primary)
		t.Setenv("F5XC_BLINDFOLD_KEY_B64", syntheticValid)

		assert.Equal(t, primary, blindFoldKeyB64(t))
	})
}

// TestNormalizePEMB64 verifies PEM normalization across raw PEM, file path,
// single-base64 PEM, string:/// URIs, and error cases.
//
// Why: Ensures F5XC_PEM_CERT and F5XC_PEM_KEY work regardless of whether the
// caller passes raw PEM text, a file path, base64, or a string:/// URI.
//
// How: Exercises normalizePEMB64 with synthetic PEM inputs and temporary files.
//
// Parameters:
//   - t: standard Go test handle.
func TestNormalizePEMB64(t *testing.T) {
	rawPEM := "-----BEGIN CERTIFICATE-----\nMIIBsynthetic\n-----END CERTIFICATE-----"
	singleB64 := base64.StdEncoding.EncodeToString([]byte(rawPEM))
	doubleB64 := base64.StdEncoding.EncodeToString([]byte(singleB64))

	t.Run("encodes-raw-pem", func(t *testing.T) {
		got, err := normalizePEMB64(rawPEM)
		require.NoError(t, err)
		assert.Equal(t, singleB64, got)
	})

	t.Run("accepts-single-base64-pem", func(t *testing.T) {
		got, err := normalizePEMB64(singleB64)
		require.NoError(t, err)
		assert.Equal(t, singleB64, got)
	})

	t.Run("strips-string-uri-prefix", func(t *testing.T) {
		got, err := normalizePEMB64("string:///" + singleB64)
		require.NoError(t, err)
		assert.Equal(t, singleB64, got)
	})

	t.Run("reads-pem-from-file", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "cert.pem")
		require.NoError(t, os.WriteFile(p, []byte(rawPEM+"\n"), 0o600))

		got, err := normalizePEMB64(p)
		require.NoError(t, err)
		assert.Equal(t, singleB64, got)
	})

	t.Run("rejects-double-base64-pem", func(t *testing.T) {
		_, err := normalizePEMB64(doubleB64)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "double-base64")
	})

	t.Run("rejects-non-pem-base64", func(t *testing.T) {
		_, err := normalizePEMB64(base64.StdEncoding.EncodeToString([]byte("not-a-pem")))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "PEM header")
	})
}

// TestCertAndKeyPairHelpers verifies that certificate and key pairs stay matched
// across env-var overrides and built-in fixture fallbacks.
//
// Why: Prevents tls: private key does not match public key errors caused by
// mixing hardcoded TestCertB64 with a custom F5XC_BLINDFOLD_SECRET.
//
// How: Exercises testCertAndClearKeyB64 and testCertAndBlindfoldKeyB64 with both
// custom env overrides and unset env fallbacks.
//
// Parameters:
//   - t: standard Go test handle.
func TestCertAndKeyPairHelpers(t *testing.T) {
	rawCert := "-----BEGIN CERTIFICATE-----\nMIIBcert\n-----END CERTIFICATE-----"
	rawKey := "-----BEGIN PRIVATE KEY-----\nMIIBkey\n-----END PRIVATE KEY-----"
	certB64 := base64.StdEncoding.EncodeToString([]byte(rawCert))
	keyB64 := base64.StdEncoding.EncodeToString([]byte(rawKey))
	blindfoldB64 := buildSyntheticBlindfoldB64("example-tenant-12345678")

	t.Run("clear-pair-uses-env-when-both-set", func(t *testing.T) {
		t.Setenv("F5XC_PEM_CERT", rawCert)
		t.Setenv("F5XC_PEM_KEY", rawKey)

		gotCert, gotKey := testCertAndClearKeyB64(t)
		assert.Equal(t, certB64, gotCert)
		assert.Equal(t, keyB64, gotKey)
	})

	t.Run("clear-pair-falls-back-when-partial", func(t *testing.T) {
		t.Setenv("F5XC_PEM_CERT", rawCert)
		t.Setenv("F5XC_PEM_CERT_FILE", "")
		t.Setenv("F5XC_PEM_KEY", "")
		t.Setenv("F5XC_PEM_KEY_FILE", "")

		gotCert, gotKey := testCertAndClearKeyB64(t)
		assert.Equal(t, TestCertB64, gotCert)
		assert.Equal(t, TestKeyB64, gotKey)
	})

	t.Run("blindfold-pair-uses-pem-cert-and-blindfold-secret", func(t *testing.T) {
		t.Setenv("F5XC_PEM_CERT", rawCert)
		t.Setenv("F5XC_BLINDFOLD_SECRET", "string:///"+blindfoldB64)
		t.Setenv("F5XC_BLINDFOLD_KEY_B64", "")

		gotCert, gotBlindfold := testCertAndBlindfoldKeyB64(t)
		assert.Equal(t, certB64, gotCert)
		assert.Equal(t, blindfoldB64, gotBlindfold)
	})

	t.Run("blindfold-pair-falls-back-to-fixtures-when-unset", func(t *testing.T) {
		t.Setenv("F5XC_PEM_CERT", "")
		t.Setenv("F5XC_PEM_CERT_FILE", "")
		t.Setenv("F5XC_BLINDFOLD_SECRET", "")
		t.Setenv("F5XC_BLINDFOLD_KEY_B64", "")
		t.Setenv("F5XCProvider_URL", "https://customer1.crt.volterra.us/api")

		gotCert, gotBlindfold := testCertAndBlindfoldKeyB64(t)
		assert.Equal(t, TestCertB64, gotCert)
		assert.Equal(t, testBlindFoldKeyB64Crt, gotBlindfold)
	})
}

// buildSyntheticBlindfoldB64 constructs a minimal valid F5 XC blindfold header
// payload for unit testing without embedding any real secret material.
//
// Why: Keeps helper unit tests self-contained and free of real tenant blobs.
//
// How: Encodes [u16 version=0][u16 tenant_len][tenant][u32 key_version=1] in
// big-endian order and returns its standard base64 string.
//
// Parameters:
//   - tenant: ASCII tenant name to place in the synthetic header.
//
// Returns:
//   - string: single-base64-encoded synthetic blindfold header.
func buildSyntheticBlindfoldB64(tenant string) string {
	buf := make([]byte, 4+len(tenant)+4)
	binary.BigEndian.PutUint16(buf[0:2], 0)
	binary.BigEndian.PutUint16(buf[2:4], uint16(len(tenant)))
	copy(buf[4:4+len(tenant)], tenant)
	binary.BigEndian.PutUint32(buf[4+len(tenant):], 1)
	return base64.StdEncoding.EncodeToString(buf)
}
