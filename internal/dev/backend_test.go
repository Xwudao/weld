package dev

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func TestResolveDevBackendTarget(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }
	env := func(values map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			value, ok := values[key]
			return value, ok
		}
	}
	config := func(path string) ([]byte, error) {
		if path != "project/config.yml" {
			t.Fatalf("path = %q", path)
		}
		return []byte("http: {addr: ':9000'}\n"), nil
	}
	for _, tc := range []struct {
		name   string
		dir    string
		env    func(string) (string, bool)
		read   func(string) ([]byte, error)
		want   string
		reject bool
	}{
		{name: "config port", dir: "project", env: noEnv, read: config, want: "http://127.0.0.1:9000"},
		{name: "env URL beats config", dir: "project", env: env(map[string]string{envInertiaDevBackend: "http://localhost:9100/"}), read: config, want: "http://localhost:9100"},
		{name: "generic env beats inertia", dir: "project", env: env(map[string]string{envDevBackend: "https://localhost:9200", envInertiaDevBackend: "http://localhost:9100"}), read: config, want: "https://localhost:9200"},
		{name: "inertia env beats HTTP_ADDR", dir: "project", env: env(map[string]string{envInertiaDevBackend: "http://localhost:9100", envHTTPAddr: ":9300"}), read: config, want: "http://localhost:9100"},
		{name: "HTTP_ADDR beats config", dir: "project", env: env(map[string]string{envHTTPAddr: "0.0.0.0:9300"}), read: config, want: "http://127.0.0.1:9300"},
		{name: "blank URL env is skipped", dir: "project", env: env(map[string]string{envDevBackend: " ", envInertiaDevBackend: ""}), read: config, want: "http://127.0.0.1:9000"},
		{name: "blank HTTP_ADDR is an error", dir: "project", env: env(map[string]string{envHTTPAddr: " "}), read: config, reject: true},
		{name: "missing config defaults", dir: "project", env: noEnv, read: func(string) ([]byte, error) { return nil, fs.ErrNotExist }, want: "http://127.0.0.1:8080"},
		{name: "read error is redacted", dir: "project", env: noEnv, read: func(string) ([]byte, error) { return nil, errors.New("secret-sentinel") }, reject: true},
		{name: "invalid YAML is redacted", dir: "project", env: noEnv, read: func(string) ([]byte, error) { return []byte("http: [secret-sentinel"), nil }, reject: true},
		{name: "dynamic port rejected", dir: "project", env: noEnv, read: func(string) ([]byte, error) { return []byte("http: {addr: ':0'}"), nil }, reject: true},
		{name: "invalid explicit URL rejected", dir: "project", env: env(map[string]string{envDevBackend: "ftp://localhost:9000"}), read: config, reject: true},
		{name: "credentials in URL rejected", dir: "project", env: env(map[string]string{envDevBackend: "http://user:secret-sentinel@localhost:9000"}), read: config, reject: true},
		{name: "explicit host and IPv6", dir: "project", env: noEnv, read: func(string) ([]byte, error) { return []byte("http: {addr: '[::1]:9443'}"), nil }, want: "http://[::1]:9443"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveDevBackendTarget(tc.dir, tc.env, tc.read)
			if tc.reject {
				if err == nil || strings.Contains(err.Error(), "secret-sentinel") {
					t.Fatalf("resolve = %q, %v; want a safe error", got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("resolve = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
