// Command genindex validates every manifest in apps/ and writes index.json.
// It uses only the standard library so the registry repo needs no go.sum.
//
// Manifests are JSON files (apps/<name>.json). Unknown keys are ignored so
// the format can grow.
//
// Besides name, description and repo, a manifest may declare version,
// verdate, checksum (SHA-256, hex) and optional lifecycle hooks
// (pre_install, post_install, pre_update, post_update, pre_uninstall,
// post_uninstall). Each hook is a string that the cmam client runs with
// `sh -c`; it must be at most 4096 bytes and contain no NUL.
// Optional fields are omitted from index.json when empty.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type manifest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Repo        string `json:"repo"`
	Version     string `json:"version,omitempty"`
	VerDate     string `json:"verdate,omitempty"`
	Checksum    string `json:"checksum,omitempty"`

	PreInstall    string `json:"pre_install,omitempty"`
	PostInstall   string `json:"post_install,omitempty"`
	PreUpdate     string `json:"pre_update,omitempty"`
	PostUpdate    string `json:"post_update,omitempty"`
	PreUninstall  string `json:"pre_uninstall,omitempty"`
	PostUninstall string `json:"post_uninstall,omitempty"`
}

// maxHookBytes mirrors the cmam client's limit on a single hook command.
const maxHookBytes = 4096

var (
	nameRe     = regexp.MustCompile(`^[a-z0-9-]+$`)
	repoRe     = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	checksumRe = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	entries, err := os.ReadDir("apps")
	if err != nil {
		return fmt.Errorf("reading apps/: %w", err)
	}

	var manifests []manifest
	var failures []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		expected := strings.TrimSuffix(e.Name(), ".json")
		m, err := parseFile(filepath.Join("apps", e.Name()), expected)
		if err != nil {
			failures = append(failures, fmt.Sprintf("apps/%s: %v", e.Name(), err))
			continue
		}
		if m.Name == "example" {
			continue // the example manifest is excluded from the index
		}
		manifests = append(manifests, m)
	}

	if len(failures) > 0 {
		return fmt.Errorf("invalid manifests:\n  %s", strings.Join(failures, "\n  "))
	}

	sort.Slice(manifests, func(i, j int) bool { return manifests[i].Name < manifests[j].Name })
	if manifests == nil {
		manifests = []manifest{}
	}

	data, err := json.MarshalIndent(manifests, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile("index.json", append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("index.json written with %d app(s)\n", len(manifests))
	return nil
}

func parseFile(path, expectedName string) (manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return manifest{}, err
	}

	var m manifest
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := dec.Decode(&m); err != nil {
		return manifest{}, fmt.Errorf("invalid JSON: %w", err)
	}
	// Reject trailing content such as a second object after the first.
	if _, err := dec.Token(); err != io.EOF {
		return manifest{}, fmt.Errorf("invalid JSON: unexpected data after top-level object")
	}

	if !nameRe.MatchString(m.Name) {
		return manifest{}, fmt.Errorf("name %q must match [a-z0-9-]+", m.Name)
	}
	if m.Name != expectedName {
		return manifest{}, fmt.Errorf("name %q does not match filename %q", m.Name, expectedName)
	}
	if m.Description == "" {
		return manifest{}, fmt.Errorf("description must not be empty")
	}
	if !repoRe.MatchString(m.Repo) {
		return manifest{}, fmt.Errorf("repo must be owner/name, got %q", m.Repo)
	}
	if m.Checksum != "" && !checksumRe.MatchString(m.Checksum) {
		return manifest{}, fmt.Errorf("checksum must be 64 lowercase hex characters (SHA-256), got %q", m.Checksum)
	}

	hooks := []struct{ key, value string }{
		{"pre_install", m.PreInstall},
		{"post_install", m.PostInstall},
		{"pre_update", m.PreUpdate},
		{"post_update", m.PostUpdate},
		{"pre_uninstall", m.PreUninstall},
		{"post_uninstall", m.PostUninstall},
	}
	for _, h := range hooks {
		if len(h.value) > maxHookBytes {
			return manifest{}, fmt.Errorf("%s is too long (%d > %d bytes)", h.key, len(h.value), maxHookBytes)
		}
		if strings.ContainsRune(h.value, 0) {
			return manifest{}, fmt.Errorf("%s must not contain a NUL byte", h.key)
		}
	}

	return m, nil
}
