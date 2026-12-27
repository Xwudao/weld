package doctor

import (
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/scaffold"
)

// inertiaFiles are the project files an Inertia project needs to serve pages.
// A missing payload file means the install is incomplete or a hand edit removed
// something the runtime references.
var inertiaFiles = []string{
	"internal/inertiaapp/app.go",
	"internal/inertiassr/manager.go",
	"internal/inertiassr/process.go",
	"web/plugins/ssr-server.ts",
	"internal/inertiaapp/shared.go",
	"internal/inertiaapp/template/app.gohtml",
	"internal/web/web.go",
	"web/package.json",
	"web/vite.config.ts",
	"web/inertia.html",
	"web/src/app.tsx",
}

// checkInertia reports the state of an Inertia project: its project files, the
// page packages recorded in the manifest, the built client manifest and SSR
// bundle, and whether a local SSR runtime is reachable in PATH. Bun is never a
// hard requirement: only check for it when SSR points at a local host.
func checkInertia(dir string, manifest *project.Manifest, lookPath func(string) (string, error), lookupEnv func(string) (string, bool), add func(string, Level, string, ...any)) {
	if manifest.FrontendKind() != project.FrontendInertia {
		return
	}
	var missing []string
	for _, rel := range inertiaFiles {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
			missing = append(missing, rel)
		}
	}
	if len(missing) > 0 {
		add("inertia", LevelFail, "missing %s; reinstall the files with `weld upgrade inertia` or restore them from the capability payload", strings.Join(missing, ", "))
	} else {
		add("inertia", LevelOK, "Go runtime, root template and frontend entry present")
	}

	var missingPages []string
	for _, page := range manifest.Pages {
		info, err := os.Stat(filepath.Join(dir, "internal", "pages", page.Name))
		if err != nil || !info.IsDir() {
			missingPages = append(missingPages, page.Name)
		}
	}
	if len(missingPages) > 0 {
		add("pages", LevelFail, "recorded page groups missing: internal/pages/%s", strings.Join(missingPages, ", internal/pages/"))
	} else {
		add("pages", LevelOK, "%d page group(s) recorded", len(manifest.Pages))
	}
	if unregistered, err := scaffold.UnregisteredPages(dir, manifest); err == nil && len(unregistered) > 0 {
		commands := make([]string, len(unregistered))
		for i, name := range unregistered {
			commands[i] = "weld add page " + name + " --adopt"
		}
		add("pages", LevelWarn, "packages under internal/pages not recorded in weld.json (not mounted by the graph): %s; run: %s",
			strings.Join(unregistered, ", "), strings.Join(commands, "; "))
	}

	if _, err := os.Stat(filepath.Join(dir, "internal", "web", "dist", ".vite", "manifest.json")); err != nil {
		add("inertia build", LevelWarn, "client build manifest is missing (internal/web/dist/.vite/manifest.json); pages answer 500 until the frontend is built: run `weld build` or `pnpm --prefix web run build:client`")
	} else {
		add("inertia build", LevelOK, "client build manifest present")
	}

	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	enabled, local, bun, err := inertiaSSRMode(dir, lookupEnv)
	if err != nil {
		add("inertia ssr endpoint", LevelWarn, "check inertia.ssr in config.yml and INERTIA_SSR_* overrides")
		return
	}
	bundle := "web/dist-ssr/app.js"
	if bun != "" {
		bundle = "internal/inertiassr/dist/app.js"
	}
	ssrBundle := filepath.Join(dir, filepath.FromSlash(bundle))
	if _, err := os.Stat(ssrBundle); err == nil {
		add("inertia ssr bundle", LevelOK, "%s present", bundle)
	} else if enabled {
		add("inertia ssr bundle", LevelWarn, "SSR is enabled but %s is missing; run `weld build`", bundle)
	} else {
		add("inertia ssr bundle", LevelOK, "not built (optional; SSR is off)")
	}

	if !enabled {
		return
	}
	if !local {
		add("inertia ssr endpoint", LevelOK, "remote SSR endpoint configured")
		return
	}
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if bun == "" {
		bun = "bun"
	}
	if _, err := lookPath(bun); err != nil {
		add("inertia ssr endpoint", LevelWarn, "local SSR configured but bun is not in PATH; install bun or run the SSR service elsewhere")
	} else {
		add("inertia ssr endpoint", LevelOK, "local SSR runtime available")
	}
}

// inertiaSSRMode returns a Bun executable only for managed mode. Never print endpoints or
// YAML errors: both can include credentials.
func inertiaSSRMode(dir string, lookup func(string) (string, bool)) (enabled, local bool, bun string, err error) {
	if raw, _ := lookup("INERTIA_SSR_URL"); strings.TrimSpace(raw) != "" {
		return true, isLoopbackURL(strings.TrimSpace(raw)), "", nil
	}
	var cfg struct {
		Inertia struct {
			SSR struct {
				Enabled bool
				Host    string
				Mode    string
				Bun     string
			}
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "config.yml")); err == nil {
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return false, false, "", err
		}
	} else if !os.IsNotExist(err) {
		return false, false, "", err
	}
	ssr := cfg.Inertia.SSR
	if value, ok := lookup("INERTIA_SSR_ENABLED"); ok {
		ssr.Enabled, err = strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return false, false, "", err
		}
	}
	if value, ok := lookup("INERTIA_SSR_MODE"); ok {
		ssr.Mode = strings.TrimSpace(value)
	}
	if ssr.Mode == "" || ssr.Mode == "managed" {
		if value, ok := lookup("INERTIA_SSR_BUN"); ok {
			ssr.Bun = strings.TrimSpace(value)
		}
		if ssr.Bun == "" {
			ssr.Bun = "bun"
		}
		return ssr.Enabled, true, ssr.Bun, nil
	}
	if value, ok := lookup("INERTIA_SSR_HOST"); ok {
		ssr.Host = value
	}
	host := strings.TrimSpace(ssr.Host)
	return ssr.Enabled, host == "" || net.ParseIP(host).IsUnspecified() || loopbackHost(host), "", nil
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && loopbackHost(u.Hostname())
}

func loopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}
