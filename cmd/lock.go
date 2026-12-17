package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/wkqco33/wcli"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/lockfile"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/registry"
)

var lockVerify bool

var lockCmd = &wcli.Command{
	Use:   "lock [package...]",
	Short: "의존성과 버전을 ppm.lock에 저장",
	Long:  "지정한 패키지의 현재 메타데이터, 버전, asset, 체크섬을 재현 가능한 lockfile로 저장합니다. --verify는 기존 ppm.lock을 레지스트리 메타데이터와 대조합니다.",
	Run: func(ctx *wcli.Context) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		fetcher := registry.NewGitHubRegistry(cfg.AuthToken, cfg.RegistryURL, cfg.Registries, cfg.TrustedOwners, cfg.RequireChecksum, cfg.RequireSignature, cfg.SignaturePublicKey)
		if lockVerify {
			return verifyLockFile("ppm.lock", fetcher, os.Stdout)
		}
		if len(ctx.Args) == 0 {
			return fmt.Errorf("requires at least 1 package")
		}
		packages, err := pkg.ResolveDependencies(ctx.Args, fetcher)
		if err != nil {
			return err
		}
		if err := lockfile.Save("ppm.lock", packages); err != nil {
			return fmt.Errorf("ppm.lock 저장 실패: %w", err)
		}
		fmt.Printf("ppm.lock에 %d개 패키지를 저장했습니다.\n", len(packages))
		return nil
	},
}

// verifyLockFile compares every ppm.lock entry with the registry metadata of the
// pinned release so a tampered or stale lockfile is caught before installing.
func verifyLockFile(path string, fetcher pkg.MetadataFetcher, out io.Writer) error {
	locked, err := lockfile.Load(path)
	if err != nil {
		return err
	}
	versioned, ok := fetcher.(pkg.VersionedMetadataFetcher)
	if !ok {
		return fmt.Errorf("lock 검증에는 버전별 메타데이터를 조회할 수 있는 레지스트리가 필요합니다")
	}

	failures := 0
	for _, lockedPackage := range locked.Packages {
		current, fetchErr := versioned.GetMetadataAt(lockedPackage.Name, lockedPackage.Version)
		if fetchErr != nil {
			fmt.Fprintf(out, "FAIL %s@%s: %v\n", lockedPackage.Name, lockedPackage.Version, fetchErr)
			failures++
			continue
		}
		if lockedPackage.Checksum != "" && current.Checksum == "" {
			fmt.Fprintf(out, "FAIL %s@%s: ppm.lock에 체크섬이 있지만 레지스트리 릴리스에 체크섬이 없습니다\n",
				lockedPackage.Name, lockedPackage.Version)
			failures++
			continue
		}
		if lockedPackage.Checksum != "" && current.Checksum != "" && !strings.EqualFold(lockedPackage.Checksum, current.Checksum) {
			fmt.Fprintf(out, "FAIL %s@%s: 체크섬 불일치 (lock=%s registry=%s)\n",
				lockedPackage.Name, lockedPackage.Version, lockedPackage.Checksum, current.Checksum)
			failures++
			continue
		}
		if lockedPackage.Source != "" && current.Source != "" && !strings.EqualFold(lockedPackage.Source, current.Source) {
			fmt.Fprintf(out, "FAIL %s@%s: 소스 URL 불일치 (lock=%s registry=%s)\n",
				lockedPackage.Name, lockedPackage.Version, lockedPackage.Source, current.Source)
			failures++
			continue
		}
		if lockedPackage.Checksum == "" {
			fmt.Fprintf(out, "WARN %s@%s: ppm.lock에 체크섬이 없습니다\n", lockedPackage.Name, lockedPackage.Version)
		}
		fmt.Fprintf(out, "OK   %s %s\n", lockedPackage.Name, lockedPackage.Version)
	}
	if failures > 0 {
		return fmt.Errorf("lock 검증 실패: %d개 패키지", failures)
	}
	fmt.Fprintf(out, "ppm.lock의 %d개 패키지가 레지스트리와 일치합니다.\n", len(locked.Packages))
	return nil
}

func init() {
	rootCmd.AddCommand(lockCmd)
	lockCmd.Flags().BoolVar(&lockVerify, "verify", "", false, "ppm.lock 항목을 레지스트리 메타데이터와 대조 검증")
}
