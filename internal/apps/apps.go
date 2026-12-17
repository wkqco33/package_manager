// Package apps defines the public app package list that ppm recommends by default.
package apps

import "fmt"

// DefaultApp is a default app package recommended by ppm.
type DefaultApp struct {
	Name        string // Package name in owner/repo format
	BinName     string // Executable name created after installation
	Description string // One-line summary description
	Homepage    string // Project homepage
}

// DefaultApps is the app package list that ppm recommends by default.
// It contains apps verified as installed on this PC and installable via ppm.
var DefaultApps = []DefaultApp{
	{Name: "wkqco33/ai-monitoring", BinName: "pcam", Description: "AI를 이용해 시스템 상태 이상을 감지하고 분석하는 PC 모니터링 도구", Homepage: "https://github.com/wkqco33/ai-monitoring"},
	{Name: "wkqco33/go-updater", BinName: "gu", Description: "Go 언어 버전 관리 및 업데이트 도구", Homepage: "https://github.com/wkqco33/go-updater"},
	{Name: "wkqco33/iggen", BinName: "iggen", Description: ".gitignore 파일을 자동으로 생성해주는 CLI 도구", Homepage: "https://github.com/wkqco33/iggen"},
	{Name: "wkqco33/note_cli", BinName: "ncli", Description: "CLI 메모 작성 앱", Homepage: "https://github.com/wkqco33/note_cli"},
	{Name: "wkqco33/ollama_client", BinName: "ollac", Description: "Ollama 로컬 LLM을 활용한 CLI 클라이언트", Homepage: "https://github.com/wkqco33/ollama_client"},
	{Name: "wkqco33/package_manager", BinName: "ppm", Description: "GitHub 저장소 기반의 빠르고 안전한 프라이빗 패키지 매니저", Homepage: "https://github.com/wkqco33/package_manager"},
	{Name: "wkqco33/pc_cleaner", BinName: "pcc", Description: "불필요한 파일 및 캐시를 정리하는 시스템 최적화 도구", Homepage: "https://github.com/wkqco33/pc_cleaner"},
	{Name: "wkqco33/pc_spec_checker", BinName: "pcsc", Description: "Linux, macOS, Windows 시스템의 하드웨어 사양 정보를 수집하고 표시하는 크로스 플랫폼 CLI 도구", Homepage: "https://github.com/wkqco33/pc_spec_checker"},
	{Name: "wkqco33/port_finder", BinName: "poff", Description: "포트 사용 프로세스 탐색 및 종료 유틸리티", Homepage: "https://github.com/wkqco33/port_finder"},
	{Name: "wkqco33/seckey_gen", BinName: "scgen", Description: "보안 시크릿 키 생성 유틸리티", Homepage: "https://github.com/wkqco33/seckey_gen"},
	{Name: "wkqco33/tdraw", BinName: "tdraw", Description: "원격 접속 환경에서 터미널로 이미지를 확인하는 CLI 뷰어", Homepage: "https://github.com/wkqco33/tdraw"},
	{Name: "wkqco33/wgen", BinName: "wgen", Description: "Go·Python·C++·Rust 프로젝트 템플릿 생성기", Homepage: "https://github.com/wkqco33/wgen"},
}

// FilterUninstalled returns default apps not installed by comparing installed package names.
// installedNames may contain full owner/repo names or repo/binary names.
func FilterUninstalled(all []DefaultApp, installedNames []string) []DefaultApp {
	installedSet := make(map[string]bool, len(installedNames)*2)
	for _, name := range installedNames {
		installedSet[name] = true
		if parts := splitOwnerRepo(name); len(parts) == 2 {
			installedSet[parts[1]] = true
		}
	}

	var uninstalled []DefaultApp
	for _, app := range all {
		parts := splitOwnerRepo(app.Name)
		repoName := app.Name
		if len(parts) == 2 {
			repoName = parts[1]
		}
		if !installedSet[app.Name] && !installedSet[repoName] && !installedSet[app.BinName] {
			uninstalled = append(uninstalled, app)
		}
	}
	return uninstalled
}

func splitOwnerRepo(name string) []string {
	for i := 0; i < len(name); i++ {
		if name[i] == '/' {
			return []string{name[:i], name[i+1:]}
		}
	}
	return nil
}

// FilterByName returns default apps matching the given package or binary names.
// It returns an error if any name does not match.
func FilterByName(all []DefaultApp, names []string) ([]DefaultApp, error) {
	if len(names) == 0 {
		return append([]DefaultApp(nil), all...), nil
	}

	appLookup := make(map[string]DefaultApp, len(all)*3)
	for _, app := range all {
		appLookup[app.Name] = app
		appLookup[app.BinName] = app
		if parts := splitOwnerRepo(app.Name); len(parts) == 2 {
			appLookup[parts[1]] = app
		}
	}

	seen := make(map[string]bool)
	var matched []DefaultApp
	for _, name := range names {
		app, found := appLookup[name]
		if !found {
			return nil, fmt.Errorf("알 수 없는 기본 앱 패키지: %s", name)
		}
		if !seen[app.Name] {
			seen[app.Name] = true
			matched = append(matched, app)
		}
	}
	return matched, nil
}
