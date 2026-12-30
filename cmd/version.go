package cmd

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

const version = "1.1.5"

var PrintVersion = &cobra.Command{
	Use:   "version",
	Short: "Print the version and build information of qcsh",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, args []string) {
		revision, cgo := buildSettings()
		fmt.Println("QUICShell v" + version)
		fmt.Println()
		fmt.Println("Environment:", runtime.Version(), runtime.GOOS, runtime.GOARCH)
		fmt.Println("Revision:", revision)
		fmt.Println("CGO:", cgo)
	},
}

func buildSettings() (string, string) {
	revision, cgo := "", "unknown"
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return revision, cgo
	}

	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "CGO_ENABLED":
			switch setting.Value {
			case "1":
				cgo = "enabled"
			case "0":
				cgo = "disabled"
			}
		}
	}
	return revision, cgo
}
