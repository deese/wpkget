package packages

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/deese/wpkget/src/internal/config"

	"gopkg.in/yaml.v3"
)

// Entry represents a single tracked package.
type Entry struct {
	Repo string `yaml:"repo"`
	// Alias distinguishes several tracked packages of one repo (a repo that
	// ships more than one tool). It is also the default binary name and the
	// default asset filter. Empty for the repo's main package.
	Alias       string `yaml:"alias,omitempty"`
	Provider   string `yaml:"provider,omitempty"` // "github" (default) or "gitlab"
	Host        string `yaml:"host,omitempty"`     // self-hosted GitLab host (empty = gitlab.com)
	Version     string `yaml:"version"`
	BinaryName  string `yaml:"binary_name,omitempty"`  // optional custom name for the installed .exe
	BinDir      string `yaml:"bin_dir,omitempty"`      // optional per-package destination directory
	Match       string `yaml:"match,omitempty"`        // optional glob pattern used to select the release asset
	All         bool   `yaml:"all,omitempty"`          // when true, all archive contents are copied to bin_dir
	KeepVersion bool   `yaml:"keep_version,omitempty"` // when true, skip update/check for this package

	// PreferZip overrides the global prefer_zip for this package; nil means
	// "use the global setting", so false can switch it off for one package.
	PreferZip *bool `yaml:"prefer_zip,omitempty"`

	// ExcludeFromAll overrides the global exclude_from_all for this package;
	// nil means "use the global list" and an empty list excludes nothing.
	ExcludeFromAll *[]string `yaml:"exclude_from_all,omitempty"`

	// MinReleaseAge overrides the global min_release_age for this package
	// ("0" disables it for this package even when the global one is set).
	MinReleaseAge string `yaml:"min_release_age,omitempty"`
}

// List is the in-memory representation of packages.yaml.
type List struct {
	Packages []Entry `yaml:"packages"`
	path     string
}

// Load reads the package list from path. If the file does not exist an empty
// list is returned (not an error).
func Load(path string) (*List, error) {
	l := &List{path: path}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, fmt.Errorf("packages: read %s: %w", path, err)
	}

	if err := yaml.Unmarshal(data, l); err != nil {
		return nil, fmt.Errorf("packages: parse %s: %w", path, err)
	}
	for _, e := range l.Packages {
		if _, err := config.ParseMinAge(e.MinReleaseAge); err != nil {
			return nil, fmt.Errorf("packages: %s: %s: %w", path, e.Repo, err)
		}
	}

	return l, nil
}

// Key returns the identifier users type and see: "owner/repo" or, for an
// aliased package, "owner/repo:alias".
func (e Entry) Key() string {
	return Key(e.Repo, e.Alias)
}

// Key joins a repo and an optional alias into the form "repo[:alias]".
func Key(repo, alias string) string {
	if alias == "" {
		return repo
	}
	return repo + ":" + alias
}

// Upsert adds a new entry or updates the version of an existing one. An entry
// is identified by repo and alias.
// binaryName, binDir and match are stored only when non-empty; existing values are
// preserved when the argument is empty (i.e. update does not clear them).
// all is always stored as-is.
func (l *List) Upsert(repo, alias, provider, host, version, binaryName, binDir, match string, all bool) {
	for i, e := range l.Packages {
		if e.Repo == repo && e.Alias == alias {
			l.Packages[i].Version = version
			if provider != "" {
				l.Packages[i].Provider = provider
			}
			if host != "" {
				l.Packages[i].Host = host
			}
			if binaryName != "" {
				l.Packages[i].BinaryName = binaryName
			}
			if binDir != "" {
				l.Packages[i].BinDir = binDir
			}
			if match != "" {
				l.Packages[i].Match = match
			}
			l.Packages[i].All = all
			return
		}
	}
	l.Packages = append(l.Packages, Entry{Repo: repo, Alias: alias, Provider: provider, Host: host, Version: version, BinaryName: binaryName, BinDir: binDir, Match: match, All: all})
}

// Remove deletes the entry for repo and alias. Returns true if it was present.
func (l *List) Remove(repo, alias string) bool {
	for i, e := range l.Packages {
		if e.Repo == repo && e.Alias == alias {
			l.Packages = append(l.Packages[:i], l.Packages[i+1:]...)
			return true
		}
	}
	return false
}

// Get returns the entry for repo and alias, or nil if not tracked.
func (l *List) Get(repo, alias string) *Entry {
	for i, e := range l.Packages {
		if e.Repo == repo && e.Alias == alias {
			return &l.Packages[i]
		}
	}
	return nil
}

// Save writes the list back to disk. It creates the parent directory if needed.
func (l *List) Save() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return fmt.Errorf("packages: create dir: %w", err)
	}

	data, err := yaml.Marshal(l)
	if err != nil {
		return fmt.Errorf("packages: marshal: %w", err)
	}

	if err := os.WriteFile(l.path, data, 0o644); err != nil {
		return fmt.Errorf("packages: write %s: %w", l.path, err)
	}

	return nil
}

// EnsureFile creates an empty package list at path if it does not exist.
func EnsureFile(path string) error {
	_, err := os.Stat(path)
	if err == nil {
		return nil
	}
	if !os.IsNotExist(err) {
		return fmt.Errorf("packages: stat %s: %w", path, err)
	}
	return (&List{path: path}).Save()
}
