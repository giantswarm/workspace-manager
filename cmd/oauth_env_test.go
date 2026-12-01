package cmd

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func lookupIn(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	}
}

func TestOAuthEnvironmentFromDeprecatedFlags(t *testing.T) {
	o := &serveOptions{
		oauthBaseURL:                  "https://wm.example.com",
		dexIssuerURL:                  "https://dex.example.com",
		dexClientID:                   "workspace-manager",
		dexClientSecret:               "secret",
		dexCAFile:                     "/etc/ca.crt",
		oauthTrustedAudiences:         "agent-platform,muster",
		ssoAllowPrivateIPJWKSHosts:    "keys.example.com",
		allowPublicClientRegistration: true,
	}
	set, deprecated := oauthEnvironment(o, lookupIn(map[string]string{"OAUTH_TRUSTED_AUDIENCES": "agent-platform,muster"}))

	require.Equal(t, map[string]string{
		"OAUTH_ISSUER":                              "https://wm.example.com",
		"OAUTH_DEX_ISSUER_URL":                      "https://dex.example.com",
		"OAUTH_DEX_CLIENT_ID":                       "workspace-manager",
		"OAUTH_DEX_CLIENT_SECRET":                   "secret",
		"OAUTH_DEX_CA_FILE":                         "/etc/ca.crt",
		"OAUTH_ALLOW_PRIVATE_IP_JWKS_HOSTS":         "keys.example.com",
		"OAUTH_ALLOW_PUBLIC_CLIENT_REGISTRATION":    "true",
		"OAUTH_PROVIDER":                            "dex",
		"OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS": "true",
	}, set)
	var flags []string
	for _, option := range deprecated {
		flags = append(flags, option.Flag)
	}
	require.Equal(t, []string{
		"oauth-base-url", "dex-issuer-url", "dex-client-id", "dex-client-secret", "dex-ca-file",
		"sso-allow-private-ip-jwks-hosts", "allow-public-client-registration",
	}, flags, "--oauth-trusted-audiences read from OAUTH_TRUSTED_AUDIENCES is not deprecated")
}

func TestOAuthEnvironmentVariablesWin(t *testing.T) {
	o := &serveOptions{oauthBaseURL: "https://old.example.com", dexClientSecret: "old"}
	set, deprecated := oauthEnvironment(o, lookupIn(map[string]string{ //nolint:gosec // G101: a file path, not a credential
		"OAUTH_ISSUER":                              "https://wm.example.com",
		"OAUTH_DEX_CLIENT_SECRET_FILE":              "/etc/dex/client-secret",
		"OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS": "false",
	}))
	require.Equal(t, map[string]string{"OAUTH_PROVIDER": "dex"}, set)
	require.Len(t, deprecated, 2, "a deprecated flag still warns when its variable wins")
}

func TestOAuthEnvironmentResourceServerOnly(t *testing.T) {
	set, _ := oauthEnvironment(&serveOptions{}, lookupIn(map[string]string{"OAUTH_ENABLE_AUTHORIZATION_SERVER": "false"}))
	require.Equal(t, map[string]string{"OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS": "true"}, set, "no provider without an authorization server")
}

func TestLoadOAuthSettingsWarnsAndRefusesOtherProviders(t *testing.T) {
	for _, name := range []string{"OAUTH_ISSUER", "OAUTH_PROVIDER", "OAUTH_DEX_ISSUER_URL", "OAUTH_DEX_CLIENT_ID", "OAUTH_DEX_CLIENT_SECRET",
		"OAUTH_ENABLE_CLIENT_ID_METADATA_DOCUMENTS", "OAUTH_GOOGLE_CLIENT_ID", "OAUTH_GOOGLE_CLIENT_SECRET", "OAUTH_GOOGLE_REDIRECT_URL"} {
		t.Setenv(name, "")
	}
	o := &serveOptions{oauthBaseURL: "https://wm.example.com", dexIssuerURL: "https://dex.example.com", dexClientID: "workspace-manager", dexClientSecret: "secret"}
	var output bytes.Buffer
	settings, err := loadOAuthSettings(o, slog.New(slog.NewTextHandler(&output, nil)))
	require.NoError(t, err)
	require.Equal(t, "https://wm.example.com", settings.Server.Issuer)
	require.NotNil(t, settings.Dex)
	require.Equal(t, "https://dex.example.com", settings.Dex.IssuerURL)
	require.True(t, settings.Server.EnableClientIDMetadataDocuments)
	require.Contains(t, output.String(), "--oauth-base-url (WORKSPACE_MANAGER_OAUTH_BASE_URL) is deprecated: set OAUTH_ISSUER")
	require.NotContains(t, output.String(), "secret\"", "the warning names the flag, not its value")

	t.Setenv("OAUTH_PROVIDER", "google")
	t.Setenv("OAUTH_GOOGLE_CLIENT_ID", "google-client")
	t.Setenv("OAUTH_GOOGLE_CLIENT_SECRET", "google-secret")
	t.Setenv("OAUTH_GOOGLE_REDIRECT_URL", "https://wm.example.com/oauth/callback")
	_, err = loadOAuthSettings(o, slog.New(slog.DiscardHandler))
	require.ErrorContains(t, err, "OAUTH_PROVIDER must be dex")
}
