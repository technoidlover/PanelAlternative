package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

type runtimeConfig struct {
	Runtime    string `json:"runtime"`
	Version    string `json:"runtime_version"`
	Entrypoint string `json:"entrypoint"`
}

var entrySegment = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func usesAppPort(runtime string) bool {
	return runtime == "node" || runtime == "java" || runtime == "dotnet"
}

func validateRuntimeEntrypoint(entry string, extensions ...string) error {
	if entry == "" || len(entry) > 128 || path.IsAbs(entry) || strings.Contains(entry, "\\") || strings.Contains(entry, "..") {
		return errors.New("invalid relative application entrypoint")
	}
	for _, segment := range strings.Split(entry, "/") {
		if !entrySegment.MatchString(segment) || segment == "." {
			return errors.New("invalid relative application entrypoint")
		}
	}
	for _, extension := range extensions {
		if path.Ext(entry) == extension {
			return nil
		}
	}
	return errors.New("entrypoint extension does not match runtime")
}

func (c *runtimeConfig) normalize() error {
	switch c.Runtime {
	case "static":
		if c.Version != "" || c.Entrypoint != "" {
			return errors.New("static runtime does not accept a version or entrypoint")
		}
	case "php":
		if c.Version == "" {
			c.Version = "8.3"
		}
		if c.Version != "8.3" || c.Entrypoint != "" {
			return errors.New("PHP currently supports version 8.3 without a custom entrypoint")
		}
	case "node":
		if c.Version == "" {
			c.Version = "24"
		}
		if c.Version != "24" {
			return errors.New("Node.js currently supports version 24")
		}
		if c.Entrypoint == "" {
			c.Entrypoint = "server.js"
		}
		return validateRuntimeEntrypoint(c.Entrypoint, ".js", ".mjs", ".cjs")
	case "java", "dotnet":
		version, entry, extension := "21", "app.jar", ".jar"
		if c.Runtime == "dotnet" {
			version, entry, extension = "10.0", "App.dll", ".dll"
		}
		if c.Version == "" {
			c.Version = version
		}
		if c.Version != version {
			return fmt.Errorf("%s currently supports version %s", c.Runtime, version)
		}
		if c.Entrypoint == "" {
			c.Entrypoint = entry
		}
		return validateRuntimeEntrypoint(c.Entrypoint, extension)
	default:
		return errors.New("runtime must be static, php, node, java or dotnet")
	}
	return nil
}

type runtimeOption struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Installed bool   `json:"installed"`
}
type runtimeCatalog struct {
	Data []runtimeOption `json:"data"`
}

func (s *Server) runtimeCatalog(ctx context.Context) (runtimeCatalog, error) {
	var out runtimeCatalog
	if s.AgentClient == nil {
		return out, errors.New("runtime catalog unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, "http://agent/v1/runtimes", nil)
	if e != nil {
		return out, e
	}
	response, e := s.AgentClient.Do(request)
	if e != nil {
		return out, errors.New("node agent unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return out, errors.New("node agent runtime catalog unavailable")
	}
	raw, e := io.ReadAll(io.LimitReader(response.Body, 16385))
	if e != nil || len(raw) > 16384 {
		return out, errors.New("invalid runtime catalog response")
	}
	if e = json.Unmarshal(raw, &out); e != nil || len(out.Data) > 16 {
		return out, errors.New("invalid runtime catalog response")
	}
	seen := map[string]bool{}
	for _, option := range out.Data {
		if seen[option.ID] || option.ID != "static" && option.ID != "php" && !usesAppPort(option.ID) {
			return runtimeCatalog{}, errors.New("invalid runtime catalog")
		}
		seen[option.ID] = true
		c := runtimeConfig{Runtime: option.ID, Version: option.Version}
		if e = c.normalize(); e != nil {
			return runtimeCatalog{}, errors.New("invalid runtime version in catalog")
		}
	}
	return out, nil
}
func (s *Server) checkRuntimeAvailable(ctx context.Context, runtime, version string) error {
	if runtime == "static" {
		return nil
	}
	catalog, e := s.runtimeCatalog(ctx)
	if e != nil {
		return e
	}
	for _, option := range catalog.Data {
		if option.ID == runtime && option.Version == version && option.Installed {
			return nil
		}
	}
	return fmt.Errorf("%s %s is not installed on the node", runtime, version)
}
func (s *Server) runtimes(w http.ResponseWriter, r *http.Request) {
	catalog, e := s.runtimeCatalog(r.Context())
	if e != nil {
		problem(w, 503, "runtime_catalog_unavailable", e.Error())
		return
	}
	writeJSON(w, 200, catalog)
}
