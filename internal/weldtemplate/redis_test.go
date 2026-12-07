package weldtemplate

import (
	"bytes"
	"go/format"
	"io/fs"
	"path"
	"strings"
	"testing"
)

// TestRedisGoTemplatesAreFormatted proves the redis payload is readable and
// gofmt-clean before rendering, not merely fixed up by the scaffolder's
// formatting pass — the same rule the http payload follows.
func TestRedisGoTemplatesAreFormatted(t *testing.T) {
	for _, file := range readDescriptor(t, "redis").Files {
		if !strings.HasSuffix(file.Source, ".go.tmpl") {
			continue
		}
		source := path.Join("capabilities/redis", file.Source)
		t.Run(source, func(t *testing.T) {
			raw, err := fs.ReadFile(FS(), source)
			if err != nil {
				t.Fatal(err)
			}
			formatted, err := format.Source(raw)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(raw, formatted) {
				t.Error("Go template is not gofmt-formatted")
			}
		})
	}
}

// TestRedisKeyShipsItsTest proves the rediskey helpers arrive with the test that
// pins them. A payload file without a declared test is a file an installed
// project silently keeps untested.
func TestRedisKeyShipsItsTest(t *testing.T) {
	shipped := map[string]bool{}
	for _, file := range readDescriptor(t, "redis").Files {
		shipped[file.Path] = true
	}
	for _, want := range []string{"internal/rediskey/rediskey.go", "internal/rediskey/rediskey_test.go"} {
		if !shipped[want] {
			t.Errorf("%s is not declared in the redis capability", want)
		}
	}
}

// TestRedisKeyTemplateIsGeneric proves the key helpers do not hardcode a
// deployment's zone or prefix: a library that assumes either decides a day
// bucket and a key name for a project that never agreed to it.
func TestRedisKeyTemplateIsGeneric(t *testing.T) {
	raw, err := fs.ReadFile(FS(), "capabilities/redis/files/rediskey.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	for _, forbidden := range []string{"FixedZone", "Asia/Shanghai", "time.Local"} {
		if strings.Contains(source, forbidden) {
			t.Errorf("rediskey carries %q, which a project has to decide", forbidden)
		}
	}
	if !strings.Contains(source, "func DateIn(t time.Time, loc *time.Location, layout string) string") {
		t.Error("DateIn does not take the zone from its caller")
	}
}
