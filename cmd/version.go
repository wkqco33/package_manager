package cmd

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/wkqco33/wcli"
)

// Version is the current version of ppm.
// It can be overridden at build time via -ldflags. (e.g. task build)
var Version = "dev"

// resolveVersion determines the version to display.
// Priority 1: Version injected via -ldflags (task build / task install)
// Priority 2: module version from `go install module@version` (debug build info)
// Otherwise "dev" is used as-is.
func resolveVersion() string {
	if Version != "dev" && Version != "" {
		return Version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return Version
}

var versionCmd = &wcli.Command{
	Use:   "version",
	Short: "ppm의 버전 번호 출력",
	Long:  `ppm의 버전 번호를 출력합니다.`,
	Run: func(ctx *wcli.Context) error {
		fmt.Printf("ppm version %s %s/%s\n", resolveVersion(), runtime.GOOS, runtime.GOARCH)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
