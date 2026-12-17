package cmd

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/wkqco33/wcli"

	"github.com/wkqco33/package_manager/internal/config"
	"github.com/wkqco33/package_manager/internal/pkg"
	"github.com/wkqco33/package_manager/internal/platform"
)

type doctorDeps struct {
	LoadConfig     func() (*config.Config, error)
	GetPackagesDir func() (string, error)
	GetCacheDir    func() (string, error)
	GetPaths       func() (*platform.Paths, error)
}

func defaultDoctorDeps() doctorDeps {
	return doctorDeps{
		LoadConfig:     config.LoadConfig,
		GetPackagesDir: config.GetPackagesDir,
		GetCacheDir:    config.GetCacheDir,
		GetPaths:       platform.GetPaths,
	}
}

var doctorFix bool

var doctorCmd = &wcli.Command{
	Use:   "doctor",
	Short: "ppm 설치 상태 진단",
	Long:  `설정·경로·권한·설치 상태를 진단합니다. --fix는 누락된 디렉터리를 만들고 설정 파일 권한을 0600으로 조정합니다.`,
	Run: func(ctx *wcli.Context) error {
		return runDoctor(defaultDoctorDeps(), doctorFix, os.Stdout)
	},
}

// runDoctor reports installation health. With fix enabled it also creates
// missing directories and tightens permission bits on the config files.
func runDoctor(deps doctorDeps, fix bool, out io.Writer) error {
	failures := 0
	fixed := 0
	cfg, err := deps.LoadConfig()
	if err != nil {
		fmt.Fprintf(out, "FAIL config: %v\n", err)
		return err
	}
	fmt.Fprintln(out, "ppm 진단 결과")
	fmt.Fprintf(out, "  OK   registry: %s\n", cfg.RegistryURL)
	if cfg.AuthToken == "" {
		fmt.Fprintln(out, "  WARN GitHub 인증 정보가 설정되지 않았습니다")
	} else {
		fmt.Fprintln(out, "  OK   GitHub 인증 정보가 설정되어 있습니다")
	}

	if reportDir(out, "install path", cfg.InstallPath, fix, &fixed) != nil {
		failures++
	}
	if !pathContains(cfg.InstallPath) {
		fmt.Fprintf(out, "  WARN install path가 PATH에 없습니다: %s\n", cfg.InstallPath)
	}

	packagesDir, err := deps.GetPackagesDir()
	if err != nil {
		fmt.Fprintf(out, "  FAIL packages path: %v\n", err)
		failures++
	} else if dirErr := reportDir(out, "packages path", packagesDir, fix, &fixed); dirErr != nil {
		failures++
	} else {
		if verifyErr := verifyPackages(out, packagesDir, cfg.InstallPath, nil); verifyErr != nil {
			fmt.Fprintf(out, "  FAIL packages: %v\n", verifyErr)
			failures++
		}
	}

	if cacheDir, cacheErr := deps.GetCacheDir(); cacheErr == nil {
		if _, statErr := os.Stat(cacheDir); statErr == nil {
			fmt.Fprintf(out, "  OK   cache path: %s\n", cacheDir)
		} else if os.IsNotExist(statErr) {
			fmt.Fprintln(out, "  OK   cache path: 아직 생성되지 않음")
		}
	}

	if deps.GetPaths != nil {
		if paths, pathErr := deps.GetPaths(); pathErr == nil {
			failures += tightenPermissions(out, paths.ConfigDir, fix, &fixed)
		}
	}

	if fixed > 0 {
		fmt.Fprintf(out, "  FIX  %d개 항목을 수정했습니다\n", fixed)
	}
	if failures > 0 {
		return fmt.Errorf("진단에서 %d개의 문제를 발견했습니다", failures)
	}
	return nil
}

// reportDir checks a required directory, creating it when fix is enabled.
func reportDir(out io.Writer, label, dir string, fix bool, fixed *int) error {
	if dir == "" {
		err := fmt.Errorf("%s가 비어 있습니다", label)
		fmt.Fprintf(out, "  FAIL %v\n", err)
		return err
	}
	info, err := os.Stat(dir)
	if err == nil {
		if !info.IsDir() {
			dirErr := fmt.Errorf("%s가 디렉터리가 아닙니다: %s", label, dir)
			fmt.Fprintf(out, "  FAIL %v\n", dirErr)
			return dirErr
		}
		fmt.Fprintf(out, "  OK   %s: %s\n", label, dir)
		return nil
	}
	if !os.IsNotExist(err) || !fix {
		dirErr := fmt.Errorf("%s를 확인할 수 없습니다: %w", label, err)
		fmt.Fprintf(out, "  FAIL %v\n", dirErr)
		return dirErr
	}
	if mkErr := os.MkdirAll(dir, 0755); mkErr != nil {
		fmt.Fprintf(out, "  FAIL %s를 생성할 수 없습니다: %v\n", label, mkErr)
		return mkErr
	}
	*fixed++
	fmt.Fprintf(out, "  FIX  %s 생성: %s\n", label, dir)
	return nil
}

// tightenPermissions checks the config directory and its secret files. Loose
// permission bits are fixed when fix is enabled and reported otherwise. Returns
// the number of failures (directories that could not be inspected).
func tightenPermissions(out io.Writer, configDir string, fix bool, fixed *int) int {
	failures := 0
	info, err := os.Stat(configDir)
	if err != nil {
		return 0
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		if fix {
			if chmodErr := os.Chmod(configDir, 0700); chmodErr != nil {
				fmt.Fprintf(out, "  FAIL config directory 권한을 조정할 수 없습니다: %v\n", chmodErr)
				failures++
			} else {
				*fixed++
				fmt.Fprintf(out, "  FIX  config directory 권한 0700: %s\n", configDir)
			}
		} else {
			fmt.Fprintf(out, "  WARN config directory 권한이 열려 있습니다(%o): %s\n", info.Mode().Perm(), configDir)
		}
	}
	for _, name := range []string{"config.yaml", "credentials"} {
		path := filepath.Join(configDir, name)
		fileInfo, statErr := os.Stat(path)
		if statErr != nil || runtime.GOOS == "windows" {
			continue
		}
		if fileInfo.Mode().Perm()&0o077 == 0 {
			continue
		}
		if !fix {
			fmt.Fprintf(out, "  WARN %s 권한이 열려 있습니다(%o)\n", name, fileInfo.Mode().Perm())
			continue
		}
		if chmodErr := os.Chmod(path, 0600); chmodErr != nil {
			fmt.Fprintf(out, "  FAIL %s 권한을 조정할 수 없습니다: %v\n", name, chmodErr)
			failures++
			continue
		}
		*fixed++
		fmt.Fprintf(out, "  FIX  %s 권한 0600\n", name)
	}
	return failures
}

var verifyCmd = &wcli.Command{
	Use:   "verify [package...]",
	Short: "설치된 패키지의 메타데이터와 바이너리 검증",
	Run: func(ctx *wcli.Context) error {
		cfg, err := config.LoadConfig()
		if err != nil {
			return err
		}
		dir, err := config.GetPackagesDir()
		if err != nil {
			return err
		}
		if err := verifyPackages(os.Stdout, dir, cfg.InstallPath, ctx.Args); err != nil {
			return err
		}
		return nil
	},
}

func pathContains(dir string) bool {
	for _, entry := range filepath.SplitList(os.Getenv("PATH")) {
		if samePath(entry, dir) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

// verifyPackages reports installed package health; every line goes to out so
// callers can direct the report.
func verifyPackages(out io.Writer, packagesDir, installPath string, names []string) error {
	installed, err := pkg.ListInstalled(packagesDir)
	if err != nil {
		return err
	}
	wanted := make(map[string]bool)
	for _, name := range names {
		wanted[name] = true
	}
	failures := 0
	matched := make(map[string]bool)
	for _, p := range installed {
		if len(wanted) > 0 && !wanted[p.Name] && !wanted[filepath.Base(p.Name)] {
			continue
		}
		for name := range wanted {
			if name == p.Name || name == filepath.Base(p.Name) {
				matched[name] = true
			}
		}
		bin := p.BinName
		if bin == "" {
			bin = filepath.Base(p.Name)
		}
		binary := filepath.Join(installPath, platform.ExecutableName(bin))
		packageDir := filepath.Join(packagesDir, filepath.Base(p.Name)+"-"+p.Version)
		if _, err := os.Stat(packageDir); err != nil {
			fmt.Fprintf(out, "FAIL %s: 패키지 디렉터리 없음\n", p.Name)
			failures++
			continue
		}
		if _, err := os.Stat(binary); err != nil {
			fmt.Fprintf(out, "FAIL %s: 바이너리 없음 (%s)\n", p.Name, binary)
			failures++
			continue
		}
		if _, err := exec.LookPath(bin); err != nil && !pathContains(installPath) {
			fmt.Fprintf(out, "WARN %s: PATH에서 바이너리를 찾을 수 없음\n", p.Name)
		}
		fmt.Fprintf(out, "OK   %s %s\n", p.Name, p.Version)
	}
	for name := range wanted {
		if !matched[name] {
			fmt.Fprintf(out, "FAIL %s: 설치된 패키지를 찾을 수 없음\n", name)
			failures++
		}
	}
	if len(installed) == 0 && len(names) == 0 {
		fmt.Fprintln(out, "OK   설치된 패키지가 없습니다")
	}
	if failures > 0 {
		return fmt.Errorf("%d개 패키지 검증 실패", failures)
	}
	return nil
}

func init() {
	rootCmd.AddCommand(doctorCmd)
	rootCmd.AddCommand(verifyCmd)
	doctorCmd.Flags().BoolVar(&doctorFix, "fix", "", false, "누락된 디렉터리 생성 및 설정 파일 권한 조정")
}
