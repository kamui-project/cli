package api

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// The update endpoint replaces these settings together. Omit managed runtime and
// service bindings that the server preserves when absent.
type githubAppSettings struct {
	ProjectID    string  `json:"project_id"`
	AppType      string  `json:"app_type"`
	DeployType   string  `json:"deploy_type"`
	LanguageType string  `json:"language_type"`
	AppSpecType  string  `json:"app_spec_type"`
	Replicas     int     `json:"replicas"`
	Owner        string  `json:"organization_name"`
	OwnerType    string  `json:"owner_type"`
	Repo         string  `json:"repository_name"`
	Branch       string  `json:"repository_branch"`
	Directory    *string `json:"directory,omitempty"`
	DatabaseID   *string `json:"database_id,omitempty"`
	HealthCheck  *string `json:"health_check_endpoint,omitempty"`
	StartCommand string  `json:"start_command"`
	PreCommand   string  `json:"pre_command"`
	SetupCommand string  `json:"setup_command"`
}

func (c *Client) BuildEnv(ctx context.Context, id string, changes map[string]bool) (map[string]bool, bool, error) {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return nil, false, fmt.Errorf("invalid app ID")
	}
	path := "/api/apps/" + url.PathEscape(id)
	var edit struct {
		githubAppSettings
		Flags     map[string]bool `json:"build_env_vars"`
		UpdatedAt *time.Time      `json:"updated_at"`
	}
	if err := c.Get(ctx, path+"/edit", &edit); err != nil {
		return nil, false, err
	}
	if edit.AppType != "dynamic" || edit.DeployType != "github" {
		return nil, false, fmt.Errorf("build settings require a GitHub web server app")
	}
	if edit.Flags == nil {
		return nil, false, fmt.Errorf("the API did not return build settings")
	}
	changed := false
	for key, setting := range changes {
		current, exists := edit.Flags[key]
		if !exists {
			return nil, false, fmt.Errorf("unknown environment variable: %s", key)
		}
		if current != setting {
			changed = true
		}
	}
	if !changed {
		return edit.Flags, false, nil
	}
	if edit.UpdatedAt == nil {
		return nil, false, fmt.Errorf("the API must support conditional settings updates before changing build access via CLI")
	}
	// Only the names are needed. Empty values preserve stored values on the server.
	masked := make(map[string]string, len(edit.Flags))
	for key := range edit.Flags {
		masked[key] = ""
	}
	update := struct {
		githubAppSettings
		EnvVars           map[string]string `json:"env_vars"`
		Flags             map[string]bool   `json:"build_env_vars"`
		ExpectedUpdatedAt *time.Time        `json:"expected_updated_at"`
	}{edit.githubAppSettings, masked, changes, edit.UpdatedAt}
	if err := c.Put(ctx, path, update, nil); err != nil {
		return nil, false, err
	}
	for key, flag := range changes {
		edit.Flags[key] = flag
	}
	return edit.Flags, true, nil
}
