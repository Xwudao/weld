package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Xwudao/weld/internal/build"
	"github.com/Xwudao/weld/internal/docker"
	"github.com/Xwudao/weld/internal/hook"
	"github.com/Xwudao/weld/internal/httpcontract"
	"github.com/Xwudao/weld/internal/project"
	"github.com/Xwudao/weld/internal/projectcfg"
)

// newBuildCommand builds `weld build`.
func newBuildCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "build",
		Short: "build the frontend and cross-compile the application",
		Long: `Build the project described by the optional weld.yml.

--dry-run lists the planned steps without running hooks or writing artifacts.
The frontend is built first when web or inertia is installed (or when
weld.yml sets build.web), then the Go binary is cross-compiled for every
build.targets entry. With no weld.yml the host platform is built once into bin/.
With --docker, build a local image using the user-owned Dockerfile created by
weld docker init; frontend and Go compilation run inside Docker, not on the host.
Docker settings use flags > build.docker in weld.yml > defaults (name:latest,
Dockerfile, linux/amd64). This does not push or deploy the image.

In Weld projects, business modules under internal/modules must be registered
in weld.json before building.

weld.yml is user-owned: weld never rewrites it and ` + "`weld add`" + ` never touches it.`,
		Args: cobra.NoArgs,
		RunE: runBuild,
	}
	cmd.Flags().Bool("docker", false, "build a local Docker image instead of host binaries")
	cmd.Flags().String("image", "", "Docker image name:tag")
	cmd.Flags().String("dockerfile", "", "Dockerfile path (default Dockerfile)")
	cmd.Flags().String("platform", "", "single Docker platform (default linux/amd64)")
	return cmd
}

// runBuild plans and applies `weld build`.
func runBuild(cmd *cobra.Command, args []string) error {
	stdout := cmd.OutOrStdout()
	dir, err := cmd.Flags().GetString("dir")
	if err != nil {
		return err
	}
	cfg, err := projectcfg.LoadOptional(dir)
	if err != nil {
		return err
	}

	// The manifest supplies the binary name and which frontend is installed. A
	// directory without a manifest still builds, using the directory name and no
	// frontend.
	var name string
	frontend := project.FrontendNone
	httpInstalled := false
	manifest, err := loadBuildTestManifest(dir)
	if err != nil {
		return err
	}
	if manifest != nil {
		name = manifest.Name
		frontend = manifest.FrontendKind()
		httpInstalled = manifest.HasCapability("http")
	}
	webInstalled := frontend != project.FrontendNone

	dockerMode, _ := cmd.Flags().GetBool("docker")
	if !dockerMode && (cmd.Flags().Changed("image") || cmd.Flags().Changed("dockerfile") || cmd.Flags().Changed("platform")) {
		return fmt.Errorf("--image, --dockerfile and --platform require --docker")
	}
	if dockerMode {
		if cfg != nil && len(cfg.Build.Targets) > 1 {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: --docker builds one image on --platform and ignores build.targets\n")
		}
		if cfg != nil && len(cfg.Build.Env) > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: --docker does not pass build.env into the image build; only build hooks receive it\n")
		}
		image, _ := cmd.Flags().GetString("image")
		dockerfile, _ := cmd.Flags().GetString("dockerfile")
		platform, _ := cmd.Flags().GetString("platform")
		dry, _ := cmd.Flags().GetBool("dry-run")
		buildEnv := buildHookEnv(cfg)
		if err := runHooks(cmd, cfg, hook.EventBuildPre, dry, buildEnv...); err != nil {
			return err
		}
		if err := syncPageRoutes(dir, frontend, dry, stdout); err != nil {
			return err
		}
		built, err := docker.Run(docker.Request{Dir: dir, Name: name, Config: cfg, Overrides: projectcfg.DockerConfig{Image: image, Dockerfile: dockerfile, Platform: platform}, WebInstalled: webInstalled, Inertia: frontend == project.FrontendInertia, HTTPInstalled: httpInstalled, Stdout: stdout, Stderr: cmd.ErrOrStderr(), DryRun: dry})
		if err != nil {
			return err
		}
		if err := runHooks(cmd, cfg, hook.EventBuildPost, dry, buildEnv...); err != nil {
			return err
		}
		if !dry {
			fmt.Fprintf(stdout, "built image %s\n", built)
		}
		return nil
	}

	_, err = buildHost(cmd, dir, name, cfg, frontend)
	return err
}

func syncPageRoutes(dir string, frontend project.FrontendKind, dry bool, out io.Writer) error {
	if frontend != project.FrontendInertia {
		return nil
	}
	changed, err := httpcontract.RefreshRoutes(dir, dry)
	if err != nil {
		return err
	}
	if changed {
		if dry {
			fmt.Fprintln(out, "dry run: generate web/src/routes.ts")
		} else {
			fmt.Fprintln(out, "generated web/src/routes.ts")
		}
	}
	return nil
}

// buildHookEnv returns the environment of the build.pre and build.post hooks:
// build.env, then the WELD_* value it must not override.
func buildHookEnv(cfg *projectcfg.Config) []string {
	return append(cfg.BuildEnv(), "WELD_BUILD_OUTPUT="+cfg.Output())
}

// buildHost runs the host build with its build.pre and build.post hooks and
// reports what it built. It is `weld build` without --docker, shared with
// `weld release` so a release builds exactly what a build does.
func buildHost(cmd *cobra.Command, dir, name string, cfg *projectcfg.Config, frontend project.FrontendKind) (*build.Result, error) {
	stdout := cmd.OutOrStdout()
	buildEnv := buildHookEnv(cfg)
	dry, _ := cmd.Flags().GetBool("dry-run")
	if err := runHooks(cmd, cfg, hook.EventBuildPre, dry, buildEnv...); err != nil {
		return nil, err
	}
	if err := syncPageRoutes(dir, frontend, dry, stdout); err != nil {
		return nil, err
	}
	result, err := build.Run(build.Request{
		DryRun:       dry,
		Dir:          dir,
		Name:         name,
		Config:       cfg,
		WebInstalled: frontend != project.FrontendNone,
		Inertia:      frontend == project.FrontendInertia,
		Stdout:       stdout,
		Stderr:       cmd.ErrOrStderr(),
	})
	if err != nil {
		return nil, err
	}
	if err := runHooks(cmd, cfg, hook.EventBuildPost, dry, buildEnv...); err != nil {
		return nil, err
	}
	if dry {
		return result, nil
	}
	if result.WebBuilt {
		fmt.Fprintln(stdout, "built frontend")
	}
	for _, binary := range result.Binaries {
		fmt.Fprintf(stdout, "built %s\n", binary)
	}
	if result.SSRBundle != "" {
		fmt.Fprintf(stdout, "Embedded Inertia SSR bundle: %s\n", result.SSRBundle)
	}
	return result, nil
}
