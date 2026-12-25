package operations

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/T4HD3R/watchpost/internal/config"
)

// SetLogLevel is deliberately not a general file writer. The operator chooses
// WATCHPOST_CONFIG at process startup; no MCP input can select a file or key.
func SetLogLevel(value, expected string, apply bool) (map[string]any, error) {
	path := strings.TrimSpace(os.Getenv("WATCHPOST_CONFIG"))
	if path == "" {
		return nil, errors.New("WATCHPOST_CONFIG must select a local YAML file")
	}
	if _, ok := os.LookupEnv("WATCHPOST_LOG_LEVEL"); ok {
		return nil, errors.New("WATCHPOST_LOG_LEVEL overrides the file; change the service environment instead")
	}
	if !slices.Contains([]string{"debug", "info", "warn", "error"}, value) {
		return nil, errors.New("log_level must be debug, info, warn or error")
	}
	dirRoot, e := os.OpenRoot(filepath.Dir(path))
	if e != nil {
		return nil, e
	}
	defer func() { _ = dirRoot.Close() }()
	name := filepath.Base(path)
	info, e := dirRoot.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, errors.New("a regular configuration file under 1 MiB is required")
	}
	if apply {
		lf, e := dirRoot.OpenFile(name+".lock", os.O_CREATE|os.O_RDWR, 0600)
		if e != nil {
			return nil, e
		}
		defer func() { _ = lf.Close() }()
		if e = lockFile(lf); e != nil {
			return nil, errors.New("another configuration edit is active")
		}
	}
	cfg, e := config.Load()
	if e != nil {
		return nil, e
	}
	raw, e := dirRoot.ReadFile(name)
	if e != nil {
		return nil, e
	}
	rev := fmt.Sprintf("%x", sha256.Sum256(raw))
	out := map[string]any{"applied": false, "previous": cfg.LogLevel, "desired": value, "revision": rev, "reload": "send SIGHUP to the service on Unix; restart on Windows"}
	if !apply {
		return out, nil
	}
	if expected == "" || expected != rev {
		return nil, errors.New("configuration revision changed; preview again")
	}
	if cfg.LogLevel == value {
		return out, nil
	}
	var doc yaml.Node
	if e = yaml.Unmarshal(raw, &doc); e != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("expected one YAML mapping")
	}
	root := doc.Content[0]
	node := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
	found := false
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "log_level" {
			root.Content[i+1].Value = value
			root.Content[i+1].Kind = yaml.ScalarNode
			root.Content[i+1].Tag = "!!str"
			found = true
			break
		}
	}
	if !found {
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "log_level"}, node)
	}
	b, e := yaml.Marshal(&doc)
	if e != nil {
		return nil, e
	}
	f, e := os.CreateTemp(filepath.Dir(path), ".watchpost-config-*")
	if e != nil {
		return nil, e
	}
	defer func() { _ = dirRoot.Remove(filepath.Base(f.Name())) }()
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return nil, e
	}
	if ce != nil {
		return nil, ce
	}
	current, e := dirRoot.ReadFile(name)
	if e != nil || !bytes.Equal(raw, current) {
		return nil, errors.New("configuration changed while editing; preview again")
	}
	if e = dirRoot.Rename(filepath.Base(f.Name()), name); e != nil {
		return nil, e
	}
	out["revision"] = fmt.Sprintf("%x", sha256.Sum256(b))
	out["applied"] = true
	return out, nil
}
