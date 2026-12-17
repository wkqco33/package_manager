package pkg

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// sourceFallbackMessage explains why the source tarball fallback was rejected in
// terms the user understands at once. When diagnostics exist, it also shows the
// detected platform and release assets to avoid confusion with auth errors.
func sourceFallbackMessage(p *Package) string {
	hint := "소스 tarball 설치는 --from-source 옵션(신뢰할 수 있는 저장소만)으로 허용할 수 있습니다"
	diagnostics := p.AssetDiagnostics
	if diagnostics == nil || diagnostics.Platform == "" {
		return fmt.Sprintf("%s %s: 릴리스 에셋을 찾지 못해 소스 tarball로 폴백했습니다; %s", p.Name, p.Version, hint)
	}
	if len(diagnostics.Available) == 0 {
		return fmt.Sprintf("%s %s: %s용 릴리스 에셋이 없습니다. 릴리스에 설치 가능한 에셋이 없습니다; %s", p.Name, p.Version, diagnostics.Platform, hint)
	}
	listed := diagnostics.Available
	omitted := 0
	if len(listed) > maxDiagnosticAssets {
		omitted = len(listed) - maxDiagnosticAssets
		listed = listed[:maxDiagnosticAssets]
	}
	summary := strings.Join(listed, ", ")
	if omitted > 0 {
		summary = fmt.Sprintf("%s 외 %d개", summary, omitted)
	}
	return fmt.Sprintf("%s %s: %s용 릴리스 에셋이 없습니다. 릴리스에 있는 에셋: %s; %s", p.Name, p.Version, diagnostics.Platform, summary, hint)
}

func buildGoSourceFallback(extractDir, binName string) (bool, error) {
	buildDir, ok := findGoBuildDir(extractDir)
	if !ok {
		return false, nil
	}
	outputPath := filepath.Join(extractDir, binName)
	cmd := exec.Command("go", "build", "-o", outputPath, ".")
	cmd.Dir = buildDir
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if msg == "" {
			msg = err.Error()
		}
		return true, fmt.Errorf("go build failed in %s: %s", buildDir, msg)
	}
	if _, err := os.Stat(outputPath); err != nil {
		return true, fmt.Errorf("go build did not produce %s: %w", outputPath, err)
	}
	return true, nil
}

func findGoBuildDir(root string) (string, bool) {
	if hasPackageMain(root) {
		return root, true
	}
	type candidate struct {
		path  string
		depth int
	}
	var candidates []candidate
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil || rel == "." {
			return nil
		}
		depth := len(strings.Split(filepath.ToSlash(rel), "/"))
		if depth > 4 {
			return filepath.SkipDir
		}
		if hasPackageMain(path) {
			candidates = append(candidates, candidate{path: path, depth: depth})
			return filepath.SkipDir
		}
		return nil
	})
	if len(candidates) == 0 {
		return "", false
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].depth != candidates[j].depth {
			return candidates[i].depth < candidates[j].depth
		}
		return candidates[i].path < candidates[j].path
	})
	return candidates[0].path, true
}

func hasPackageMain(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if strings.Contains(string(data), "package main") {
			return true
		}
	}
	return false
}
