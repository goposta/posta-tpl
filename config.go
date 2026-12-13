// SPDX-License-Identifier: Apache-2.0

package postatpl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const ConfigFile = "posta.yaml"

type Config struct {
	DefaultProfile string                   `yaml:"default_profile"`
	Profiles       map[string]ProfileConfig `yaml:"profiles"`
}

type ProfileConfig struct {
	URL       string `yaml:"url"`
	Workspace string `yaml:"workspace,omitempty"`
	APIKeyEnv string `yaml:"api_key_env,omitempty"`
}

type Profile struct {
	Name      string
	URL       string
	Workspace string
	APIKey    string
}

// LoadConfig reads dir/posta.yaml; a missing file gives an empty Config, so the environment alone can configure a client.
func LoadConfig(dir string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, ConfigFile))
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", ConfigFile, err)
	}
	return &c, nil
}

// Profile picks a profile (name, POSTA_PROFILE, the default, or the only one), then lets POSTA_URL, POSTA_WORKSPACE_ID and the key variable override it.
func (c *Config) Profile(name string) (Profile, error) {
	if name == "" {
		name = os.Getenv("POSTA_PROFILE")
	}
	if name == "" {
		name = c.DefaultProfile
	}
	if name == "" && len(c.Profiles) == 1 {
		for n := range c.Profiles {
			name = n
		}
	}
	var pc ProfileConfig
	if name != "" {
		var ok bool
		if pc, ok = c.Profiles[name]; !ok {
			return Profile{}, fmt.Errorf("profile %q is not in %s (have: %s)", name, ConfigFile, strings.Join(profileNames(c), ", "))
		}
	}
	p := Profile{Name: name, URL: pc.URL, Workspace: pc.Workspace}
	if v := os.Getenv("POSTA_URL"); v != "" {
		p.URL = v
	}
	if v := os.Getenv("POSTA_WORKSPACE_ID"); v != "" {
		p.Workspace = v
	}
	keyEnv := pc.APIKeyEnv
	if keyEnv == "" {
		keyEnv = "POSTA_API_KEY"
	}
	p.APIKey = os.Getenv(keyEnv)
	p.URL = strings.TrimRight(p.URL, "/")
	if p.URL == "" {
		return p, fmt.Errorf("no server URL: set url in %s or POSTA_URL", ConfigFile)
	}
	if p.APIKey == "" {
		return p, fmt.Errorf("no API key: set %s", keyEnv)
	}
	return p, nil
}

func profileNames(c *Config) []string {
	names := make([]string, 0, len(c.Profiles))
	for n := range c.Profiles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
