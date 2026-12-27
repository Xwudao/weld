package dev

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	envDevBackend         = "WELD_DEV_BACKEND"
	envInertiaDevBackend  = "INERTIA_DEV_BACKEND"
	envHTTPAddr           = "HTTP_ADDR"
	defaultBackendAddress = ":8080"
)

// resolveDevBackendTarget returns the HTTP origin the Vite dev proxy should
// target. weld dev reads config.yml itself so the frontend never parses YAML;
// explicit overrides still mirror the Go server's precedence.
func resolveDevBackendTarget(dir string, lookupEnv func(string) (string, bool), readFile func(string) ([]byte, error)) (string, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	if readFile == nil {
		readFile = os.ReadFile
	}
	for _, name := range []string{envDevBackend, envInertiaDevBackend} {
		raw, ok := lookupEnv(name)
		if !ok || strings.TrimSpace(raw) == "" {
			continue
		}
		return normalizeDevBackendURL(raw, name)
	}
	if raw, ok := lookupEnv(envHTTPAddr); ok {
		if strings.TrimSpace(raw) == "" {
			return "", fmt.Errorf("%s is set but blank", envHTTPAddr)
		}
		return backendTargetFromAddr(raw, envHTTPAddr)
	}
	raw, err := readFile(filepath.Join(dir, "config.yml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return backendTargetFromAddr(defaultBackendAddress, "default http.addr")
		}
		// Do not echo the read error: configuration files can contain secrets.
		return "", errors.New("cannot read config.yml for the Vite dev proxy")
	}
	var cfg struct {
		HTTP struct {
			Addr string `yaml:"addr"`
		} `yaml:"http"`
	}
	// Only http.addr is decoded. Ignore every other section and never surface a
	// YAML parser error, which can quote the line that contains a credential.
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return "", errors.New("cannot parse config.yml for the Vite dev proxy")
	}
	addr := strings.TrimSpace(cfg.HTTP.Addr)
	if addr == "" {
		addr = defaultBackendAddress
	}
	return backendTargetFromAddr(addr, "config.yml: http.addr")
}

func normalizeDevBackendURL(raw, source string) (string, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return "", fmt.Errorf("%s must be an http(s) URL without credentials", source)
	}
	return strings.TrimRight(raw, "/"), nil
}

func backendTargetFromAddr(addr, source string) (string, error) {
	addr = strings.TrimSpace(addr)
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("%s must be a host:port listen address", source)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("%s must use a fixed port between 1 and 65535", source)
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port), nil
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, entry := range env {
		if strings.HasPrefix(entry, prefix) {
			return strings.TrimPrefix(entry, prefix)
		}
	}
	return ""
}

func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	out := append([]string(nil), env...)
	for i, entry := range out {
		if strings.HasPrefix(entry, prefix) {
			out[i] = prefix + value
			return out
		}
	}
	return append(out, prefix+value)
}
