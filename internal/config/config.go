// Package config provides configuration management for the Kamui CLI.
// It handles reading and writing credentials and settings to the config file.
package config

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultAPIURL is the default Kamui API endpoint
	DefaultAPIURL = "https://api.kamui-platform.com"

	// ConfigDirName is the name of the config directory
	ConfigDirName = ".kamui"

	// ConfigFileName is the name of the config file
	ConfigFileName = "config.json"
)

// Config represents the CLI configuration stored on disk
type Config struct {
	// AccessToken is the OAuth access token for API authentication
	AccessToken string `json:"access_token,omitempty"`

	// RefreshToken is the OAuth refresh token for obtaining new access tokens
	RefreshToken string `json:"refresh_token,omitempty"`

	// ExpiresAt is the expiration time of the access token
	ExpiresAt time.Time `json:"expires_at,omitempty"`

	// APIURL is the base URL of the Kamui API
	APIURL string `json:"api_url,omitempty"`

	// ClientID is the OAuth client ID from dynamic registration
	ClientID string `json:"client_id,omitempty"`

	// ClientSecret is the OAuth client secret from dynamic registration
	ClientSecret string `json:"client_secret,omitempty"`
}

// Manager handles configuration file operations
type Manager struct {
	configPath string
}

// NewManager creates a new configuration manager
func NewManager() (*Manager, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	return &Manager{configPath: filepath.Join(dir, ConfigFileName)}, nil
}

// Dir separates credentials and daemon state when testing another environment.
func Dir() (string, error) {
	if dir := os.Getenv("KAMUI_CONFIG_DIR"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("KAMUI_CONFIG_DIR must be an absolute path")
		}
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ConfigDirName), nil
}

// NewManagerWithPath creates a new configuration manager with a custom path
// This is useful for testing
func NewManagerWithPath(configPath string) *Manager {
	return &Manager{configPath: configPath}
}

// Load reads the configuration from disk
// Returns an empty config if the file doesn't exist
func (m *Manager) Load() (*Config, error) {
	data, err := os.ReadFile(m.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Return default config if file doesn't exist
			return &Config{
				APIURL: DefaultAPIURL,
			}, nil
		}
		return nil, err
	}

	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}

	// Set default API URL if not specified
	if config.APIURL == "" {
		config.APIURL = DefaultAPIURL
	}

	return &config, nil
}

// Save writes the configuration to disk
func (m *Manager) Save(config *Config) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return writePrivateFile(m.configPath, data)
}

// ConnectionKey derives an issuer-specific key while the caller holds LockAuth.
// Older CLI processes can rewrite config.json, so keep the seed beside it.
func (m *Manager) ConnectionKey(issuer string) (string, error) {
	path := m.configPath + ".connection-seed"
	seed, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		seed = make([]byte, 32)
		if _, err := rand.Read(seed); err != nil {
			return "", err
		}
		err = writePrivateFile(path, seed)
	}
	if err != nil {
		return "", err
	}
	if len(seed) != 32 {
		return "", errors.New("invalid CLI connection seed")
	}
	mac := hmac.New(sha256.New, seed)
	mac.Write([]byte(issuer))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func writePrivateFile(path string, data []byte) error {
	configDir := filepath.Dir(path)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return err
	}
	// Publish atomically so another CLI process never reads half a token refresh.
	f, err := os.CreateTemp(configDir, ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Clear removes all authentication data from the config
func (m *Manager) Clear() error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	// Clear auth-related fields (keep client credentials for re-login)
	config.AccessToken = ""
	config.RefreshToken = ""
	config.ExpiresAt = time.Time{}

	return m.Save(config)
}

// Delete removes the config file entirely
func (m *Manager) Delete() error {
	err := os.Remove(m.configPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// IsLoggedIn checks if valid credentials are stored
func (m *Manager) IsLoggedIn() bool {
	config, err := m.Load()
	if err != nil {
		return false
	}

	if config.AccessToken == "" {
		return false
	}

	// Check if token is expired (with 1 minute buffer)
	if !config.ExpiresAt.IsZero() && time.Now().Add(time.Minute).After(config.ExpiresAt) {
		return false
	}

	return true
}

// GetAccessToken returns the current access token
// Returns an error if not logged in or token is expired
func (m *Manager) GetAccessToken() (string, error) {
	config, err := m.Load()
	if err != nil {
		return "", err
	}

	if config.AccessToken == "" {
		return "", errors.New("not logged in")
	}

	// Check if token is expired
	if !config.ExpiresAt.IsZero() && time.Now().After(config.ExpiresAt) {
		return "", errors.New("token expired")
	}

	return config.AccessToken, nil
}

// apiURLWarnOnce makes sure a corrupted/malicious api_url emits exactly
// one warning per process even when GetAPIURL is called many times by
// downstream services.
var apiURLWarnOnce sync.Once

// validateAPIURL enforces the constraints required to keep apiURL safe
// for use in subprocess argv (registerClaudeCode used to embed it via
// `--header "Authorization: Bearer ..."`) and for header construction:
//   - https only — http/file/javascript schemes are rejected to prevent
//     downgrade or scheme-confusion attacks
//   - non-empty Host
//   - no leading "-" — defense in depth against argv injection if the
//     URL is ever passed to a child process expecting flag-style args
//   - no embedded userinfo — credentials in the URL would round-trip to
//     anywhere we use the URL, including logs
func validateAPIURL(s string) error {
	if s == "" {
		return errors.New("api url is empty")
	}
	if strings.HasPrefix(s, "-") {
		return fmt.Errorf("api url must not start with '-': %q", s)
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("api url is not a valid URL: %w", err)
	}
	if u.Scheme != "https" {
		return fmt.Errorf("api url must use https scheme (got %q)", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("api url must have a host")
	}
	if u.User != nil {
		return errors.New("api url must not embed userinfo")
	}
	return nil
}

// GetAPIURL returns the configured API URL. A stored value that fails
// validation falls back to DefaultAPIURL with a one-shot stderr
// warning, which preserves CLI behavior on the happy path while
// closing the SSRF / argv-injection vector when the on-disk config
// has been tampered with.
func (m *Manager) GetAPIURL() (string, error) {
	config, err := m.Load()
	if err != nil {
		return "", err
	}

	if config.APIURL == "" {
		return DefaultAPIURL, nil
	}

	if err := validateAPIURL(config.APIURL); err != nil {
		apiURLWarnOnce.Do(func() {
			fmt.Fprintf(os.Stderr, "⚠ ignoring invalid api_url in config (%v); using default %s\n", err, DefaultAPIURL)
		})
		return DefaultAPIURL, nil
	}

	return config.APIURL, nil
}

// GetClientCredentials returns the stored OAuth client credentials
// Returns empty strings if not registered
func (m *Manager) GetClientCredentials() (clientID, clientSecret string, err error) {
	config, err := m.Load()
	if err != nil {
		return "", "", err
	}

	return config.ClientID, config.ClientSecret, nil
}

// SaveClientCredentials saves OAuth client credentials to the config
func (m *Manager) SaveClientCredentials(clientID, clientSecret string) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	config.ClientID = clientID
	config.ClientSecret = clientSecret

	return m.Save(config)
}

// SaveTokens saves OAuth tokens to the config
func (m *Manager) SaveTokens(accessToken, refreshToken string, expiresIn int) error {
	config, err := m.Load()
	if err != nil {
		return err
	}

	config.AccessToken = accessToken
	config.RefreshToken = refreshToken

	if expiresIn > 0 {
		config.ExpiresAt = time.Now().Add(time.Duration(expiresIn) * time.Second)
	}

	return m.Save(config)
}

// ConfigPath returns the path to the config file
func (m *Manager) ConfigPath() string {
	return m.configPath
}
