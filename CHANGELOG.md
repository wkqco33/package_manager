# 변경 이력 (CHANGELOG.md)

## [0.2.17] - 2026-12-17

### 개선 사항 (Refactoring)

- **서명 검증 메모리 사용 개선 ([verify.go](internal/pkg/verify.go), [archivebytes_mmap.go](internal/pkg/archivebytes_mmap.go))**
  - `crypto/ed25519`는 전체 메시지 검증만 제공하므로 아카이브 전체를 메모리로 읽어야 했습니다. Linux/macOS/BSD에서는 파일을 읽기 전용으로 메모리 매핑해 힙 복사 없이 검증하고, 매핑이 불가능한 플랫폼은 정확한 크기의 버퍼로 한 번에 읽습니다.
- **테스트용 전역 변수 제거**
  - `RetryBaseDelay`(레지스트리 재시도 간격), `SymlinksSupported`(tar 심볼릭 링크 지원), `devicePollIntervalFloor`(Device Flow 폴링 간격)를 패키지 전역 변수 대신 클라이언트 필드·함수 인자로 전달해, 병렬 테스트에서도 데이터 레이스가 없도록 정리했습니다.

## [0.2.16] - 2026-12-17

### 수정 사항 (Fixed)

- **`ppm config set`이 해석된 인증 토큰을 config.yaml에 기록하던 문제**
  - 설정 변경 시 `LoadConfig`를 사용해 환경 변수·credential store·`gh`에서 해석된 토큰이 config.yaml에 저장될 수 있었습니다.
  - 이제 `config.LoadRawConfig`로 파일에 저장된 값만 읽어 갱신하므로 다른 키를 바꿔도 토큰이 새로 기록되지 않습니다.

### 추가 사항 (Added)

- **버전 고정 설치와 제약 기반 의존성 해석**
  - `ppm install owner/repo@v1.2.3`, `ppm info owner/repo@v1.2.3`처럼 `@태그`로 특정 릴리스를 지정할 수 있습니다(`internal/pkg.SplitSpec`, `GetMetadataAt`).
  - `dependency_constraints` 제약은 이제 제약을 만족하는 **가장 높은 릴리스**를 선택합니다(`GetMetadataMatching`). 최신 릴리스가 제약을 벗어나도 `v0.2.x` 같은 이전 릴리스를 설치합니다.
  - `ppm install --locked name@version`은 `ppm.lock`의 버전과 일치할 때만 설치하고, 다르면 오류로 알립니다(`selectLockedPackages`).
- **릴리스 서명 도구: `ppm package keygen` / `ppm package sign`**
  - `keygen`은 Ed25519 키 쌍을 생성해 개인키를 `0600` 파일로 저장하고 `signature_public_key`용 공개키(base64)를 출력합니다.
  - `sign`은 아카이브마다 `{파일}.sha256`과 `{파일}.sig`를 생성해 `require_checksum`·`require_signature` 검증에 바로 사용할 수 있습니다(`internal/pkg/sign.go`).
- **병렬 설치**: `ppm install --concurrency N`(기본 4)으로 여러 패키지를 동시에 내려받고 설치합니다. 같은 바이너리 이름(패키지 기본 이름 또는 `bin_name`)을 쓰는 패키지는 캐시·압축 해제·링크 경로가 겹치므로 입력 순서대로 직렬 처리하고, 실패 목록은 입력 순서를 유지하며 `--atomic` 롤백도 그대로 동작합니다(`internal/app/install.go`).
- **`ppm config set`으로 모든 설정 키 변경**: `registries`, `trusted_owners`(쉼표 구분 목록), `require_checksum`, `require_signature`(true/false), `signature_public_key`(Ed25519 공개키 검증)를 지원합니다.
- **커버리지 하한 게이트**: `task coverage:check`(기본 65%, `COVERAGE_MIN`으로 조정)를 추가하고 `task verify`와 CI에 포함했습니다.
- **`ppm doctor --fix`**: 누락된 install/packages 디렉터리를 만들고 `config.yaml`·`credentials`·설정 디렉터리 권한을 `0600`/`0700`으로 조정합니다. `--fix` 없이는 경고/실패만 보고합니다.
- **캐시 선별 삭제**: `ppm cache clean --older-than 168h`, `--max-size 500MB`(예: `500MB`, `1GiB`)로 오래된 파일부터 정리합니다.
- **`ppm lock --verify`**: `ppm.lock`의 각 항목을 해당 태그 메타데이터와 대조해 체크섬 불일치·릴리스 부재를 실패로 보고하고, 체크섬이 없는 항목은 경고합니다.
- **API 재시도/백오프**: 레지스트리 API의 `429`/`5xx` 응답을 `Retry-After`(최대 30초) 또는 지수 백오프로 최대 3회 시도(2회 재시도)합니다. 자산 다운로드는 자체 재시도 루프를 유지해 중첩 재시도하지 않습니다.
- **lock 검증 강화**: `ppm lock --verify`는 체크섬·소스 URL 불일치를 실패로, lock에 체크섬이 있으나 레지스트리에 없거나 lock에 체크섬이 없는 경우를 각각 실패/경고로 보고합니다.
- **Windows tar 심볼릭 링크 처리**: 심볼릭 링크 항목을 만들 수 없는 플랫폼에서는 설치를 실패시키지 않고 경고를 남기고 건너뜁니다.
- **Device Flow 테스트**: 인증 코드 요청 실패, `authorization_pending`/`slow_down`/`access_denied`/`expired_token`, `gh` 재사용, `Logout`·`Status` 경로를 테스트로 고정했습니다.

## [0.2.15] - 2026-12-17

### 수정 사항 (Fixed)

- **서명 검증 후 아카이브 추출 실패 수정 ([verify.go](internal/pkg/verify.go), [github_release.go](internal/registry/github_release.go))**
  - `verifySignature`가 검증 후 파일 오프셋을 되감지 않아, 서명이 있는 패키지는 추출이 EOF에서 시작해 실패했습니다. 이제 검증 성공 후 오프셋을 0으로 되돌립니다.
  - 서명·공개키 형식 오류는 아카이브를 읽기 전에 검증해 큰 다운로드에서 불필요한 읽기를 피합니다.
  - `GetMetadata`가 설정된 `signature_public_key`를 패키지로 전달하지 않아, `.sig` asset이 있는 릴리스 설치가 항상 공개키 오류로 실패했습니다. 이제 서명과 함께 공개키를 전달합니다.
- **디버그 로그 stderr 일관성 ([logger.go](internal/logger/logger.go))**
  - `slog` 핸들러가 초기화 시점의 `os.Stderr`를 고정해, 다른 로그와 달리 stderr 리다이렉트를 따르지 않았습니다. 쓰기 시점의 `os.Stderr`를 사용하도록 수정했습니다.
- **비활성화 상태 스피너 출력 제거 ([progress.go](internal/ui/progress.go))**
  - 애니메이션이 꺼져 있거나 터미널이 아닌 환경에서 `Spinner.Stop`이 줄 지우기 이스케이프(`\r\033[K`)를 출력하던 문제를 수정했습니다.

### 변경 사항 (Changed)

- **오류 종류에 따른 종료 코드 구분 ([root.go](cmd/root.go), [main.go](main.go))**
  - `cmd.Run`이 오류를 `cmd.PrintError`로 출력해 `[CODE] 메시지: 원인` 형태를 노출하고, `CodeInvalidInput`은 종료 코드 `2`, 그 밖의 오류는 `1`을 반환합니다. `main.go`의 직접 출력은 제거했습니다.
- **아카이브·레지스트리 하드닝 ([zip.go](internal/archive/zip.go), [github_release.go](internal/registry/github_release.go), [github_assets.go](internal/registry/github_assets.go))**
  - zip 항목의 권한에서 setuid/setgid/sticky 비트를 제거하고, 공개 릴리스 페이지 응답 크기를 4 MiB로 제한합니다.
- **검증 게이트 통합 ([Taskfile.yml](Taskfile.yml), [ci.yml](.github/workflows/ci.yml), [release.yml](.github/workflows/release.yml))**
  - `task verify`(fmt:check·lint·test·test-race·build)와 `task fmt:check`를 추가하고 CI가 `task verify`와 `task build-all`을 실행합니다.
  - 릴리스 워크플로우는 태그 푸시에서도 포맷·vet·test·race 검증을 먼저 통과해야 빌드합니다.
- **문서 동기화 ([AGENTS.md](AGENTS.md), [README.md](README.md), [config.yaml.example](config.yaml.example))**
  - `config.yaml.example`과 README에 `require_signature`, `signature_public_key`, `ppm search`를 문서화했습니다.
  - AGENTS.md의 구조·명령·게이트·언어 규칙을 실제 코드와 전역 규칙에 맞게 갱신했습니다.

### 개선 사항 (Refactoring)

- **대형 파일을 책임 단위로 분리 (동작 변경 없음)**
  - `internal/registry/github.go` → `github.go`(클라이언트·HTTP), `github_release.go`(릴리스·검색 메타데이터), `github_assets.go`(asset 선택·사이드카·owner 신뢰), `github_download.go`(다운로드).
  - `internal/pkg/package.go` → `package.go`(모델·제거·목록), `install.go`(설치 파이프라인), `verify.go`(체크섬·서명), `sourcebuild.go`(소스 빌드 폴백).
- **테스트 추가**: `internal/apperr`·`internal/logger`·`internal/ui`(색상·진행바·스피너·ProgressReader) 테스트를 추가해 커버리지를 `apperr` 100%, `logger` 100%, `ui` 92.2%로 높였습니다.
- **`CHANGELOG.md` 이력 정리**: 누락된 `0.2.12`(GitHub OAuth Device Flow 인증 추가) 섹션을 태그 이력으로 복원하고, 태그가 없는 `1.1.0` 항목에 표기를 추가했습니다.

### 추가 사항 (Added)

- **보안·롤백 회귀 테스트**: 신뢰 owner와 체크섬·서명 필수 설정, zip 경로 이탈·크기 제한·특수 권한, 바이너리 아카이버, credential `0600` 파일 fallback, `--atomic` 롤백, 종료 코드·오류 출력.
- **`persistentStore` 주입 구조 ([auth.go](internal/auth/auth.go))**: keyring과 credential 경로를 필드로 분리해 파일 fallback을 격리 테스트할 수 있습니다.

## [0.2.14] - 2026-12-15

### 변경 사항 (Changed)

- 기본 앱 목록에서 통합된 템플릿 생성기를 반영: `wkqco33/cli_template`(`wtemp`)·`wkqco33/cpp_generator`(`cppgen`)·`wkqco33/wpygen` 항목을 `wkqco33/wgen`(`wgen`) 하나로 교체

## [0.2.13] - 2026-09-21

### 개선 사항 (Refactoring)

- **소스 tarball 폴백 거부 메시지 구체화 ([package.go](internal/pkg/package.go), [github.go](internal/registry/github.go))**
  - 릴리스에 현재 플랫폼용 바이너리 asset이 없어 설치가 중단될 때, 감지된 플랫폼(`darwin/arm64` 등)과 릴리스에 존재하는 설치 가능한 asset 목록을 함께 안내합니다.
  - 체크섬·서명 사이드카는 목록에서 제외하고, 10개를 넘으면 `외 N개`로 요약합니다.
  - 진단 정보(`AssetDiagnostics`)는 `ppm-meta.json`과 `ppm.lock`에 직렬화하지 않습니다.

- **인증 소스 가시성 강화 (`ppm auth status` / `ppm auth logout`) ([auth.go](cmd/auth.go), [auth.go](internal/auth/auth.go), [config.go](internal/config/config.go))**
  - `ppm auth status`가 해석 우선순위대로 모든 인증 소스(`PPM_AUTH_TOKEN`, `GITHUB_TOKEN`, `config.yaml`, credential store, `gh`)의 감지 여부를 표시합니다.
  - `ppm auth logout`이 ppm이 저장한 토큰만 삭제된다는 점과, 남아 있는 `gh`·환경 변수 토큰의 해제 방법(`gh auth logout --hostname github.com`, `unset`)을 안내합니다.
  - `ppm auth login`이 `gh` 토큰을 재사용할 때 ppm에 별도 토큰을 저장하지 않음을 명시합니다.
  - `config.ReadConfigToken`을 추가해 `config.yaml`의 원시 `auth_token`과 해석된 토큰(`LoadConfig`)을 구분합니다.

### 테스트 (Tests)

- **테스트 경로 환경 격리 보강 ([package_test.go](internal/pkg/package_test.go), [install_integration_test.go](internal/pkg/install_integration_test.go), [apps_test.go](cmd/apps_test.go), [apps_test.go](internal/app/apps_test.go), [update_test.go](internal/app/update_test.go), [install_test.go](internal/app/install_test.go))**
  - `platform.GetPaths()`는 `HOME`보다 `APPDATA`·`LOCALAPPDATA`·`PPM_CONFIG_DIR`·`XDG_CONFIG_HOME` 같은 명시적 경로를 우선하므로, 테스트 헬퍼가 이 변수들을 모두 격리하도록 수정했습니다.
  - `APPDATA`·`LOCALAPPDATA`는 임시 홈 하위 경로로 명시하고(비우면 Go 도구체인이 `GOCACHE`를 찾지 못합니다), `PPM_*`·`XDG_*`는 비웁니다.
  - 그렇지 않으면 해당 변수가 설정된 CI 러너에서 모든 테스트가 러너의 실제 홈·캐시 디렉터리를 공유해, 이전 실행의 잔여물 때문에 실행 순서에 따라 실패했습니다.
  - 패키지 디렉터리와 캐시 디렉터리가 격리된 임시 홈 아래에 있는지 검증하는 테스트를 추가했습니다.

## [0.2.12] - 2026-09-20

### 추가 사항 (Features)

- **GitHub OAuth Device Flow 인증 추가 ([auth.go](internal/auth/auth.go), [auth.go](cmd/auth.go))**
  - `ppm auth login`으로 `gh` 인증을 재사용하거나 OAuth Device Flow로 로그인합니다.
  - 토큰은 OS credential store에 저장하고, 사용할 수 없는 환경에서는 권한 `0600`의 `credentials` 파일을 fallback으로 사용합니다.
  - `ppm auth status`로 현재 사용 중인 인증 소스를, `ppm auth logout`으로 ppm이 저장한 인증 정보를 삭제합니다.

## [0.2.11] - 2026-09-15

### 추가 사항 (Features)

- **기본 앱 자동 설치 및 고루틴 동시성 지원 (`ppm apps --install`) ([apps.go](cmd/apps.go), [apps.go](internal/app/apps.go))**
  - `--install` (`-i`) 플래그로 미설치된 기본 앱들을 자동 감지하여 한 번에 설치할 수 있습니다.
  - Bounded Concurrency(세마포어 채널) 워커 풀을 적용해 메타데이터 조회 및 아카이브 다운로드를 병렬 처리하여 설치 시간을 극적으로 단축했습니다.
  - `--all` (`-a`): 이미 설치된 앱을 포함하여 모든 기본 앱 설치/재설치 지원.
  - `--concurrency` (`-c`): 동시 설치 고루틴 수 지정 (기본값: 4).
  - `--dry-run`: 실제 설치 없이 설치 계획 확인 지원.
  - `ppm apps -i [package...]`: 원하는 기본 앱만 지정하여 설치 지원.
  - 기본 앱 목록에 `ai-monitoring`, `package_manager`, `pc_spec_checker` 추가 (총 14개).

- **기본 앱 패키지 소개 커맨드 ([apps.go](cmd/apps.go), [apps.go](internal/apps/apps.go))**
  - `ppm apps` 커맨드로 ppm으로 설치 가능한 기본 앱 패키지 목록을 소개합니다.
  - 각 앱의 설명·홈페이지와 함께 설치 상태를 표시하며, `--json` 플래그로 자동화에 활용할 수 있습니다.

## [1.1.0] - 2026-07-16 (태그 없음, 0.2.x 이전 버전 번호)

### 개선 사항 (Refactoring)

- **Zip 압축 해제 성능 개선 ([zip.go](internal/archive/zip.go))**
  - Zip 아카이브 해제 시 대용량 패키지의 힙 메모리 점유를 방지하기 위해 임시 파일 스트리밍 방식(`os.CreateTemp` 및 `zip.NewReader`)을 사용합니다.
- **바이너리 설치 및 교체 안정성 강화 ([install.go](internal/archive/install.go))**
  - 실행 파일 교체 시 백업과 롤백을 사용해 Windows 및 Unix 환경의 파일 잠금과 복사 실패를 안전하게 처리합니다.
- **HTTP Client 타임아웃 구성 분리 ([github.go](internal/registry/github.go))**
  - API 요청과 소스 다운로드에 서로 다른 timeout을 적용합니다.
- **데이터 정합성 검증 도입 ([package.go](internal/pkg/package.go))**
  - `Package` 필수 속성 검증을 추가했습니다.
- **프로그레스바 렌더링 출력 개선 ([package.go](internal/pkg/package.go))**
  - 다운로드와 압축 해제 진행 상태가 올바르게 종료되도록 수정했습니다.
- **아카이브 실행 파일 링크 로직 단일화 ([install.go](internal/archive/install.go), [tar.go](internal/archive/tar.go), [zip.go](internal/archive/zip.go))**
  - 실행 파일 검색 및 링크 로직을 공통 함수로 통합했습니다.
- **GitHub HTTP 요청 생성 구조 개선 ([github.go](internal/registry/github.go))**
  - 요청 생성 및 인증 헤더 설정을 공통 헬퍼로 통합했습니다.
- **로컬 아카이브 캐싱 시스템 구현 ([platform.go](internal/platform/platform.go), [config.go](internal/config/config.go), [package.go](internal/pkg/package.go))**
  - 플랫폼별 캐시에 다운로드를 임시 파일로 저장한 뒤 성공 시 승격하여 캐시 오염을 방지합니다.
- **데이터 스키마 기반 의존성 관리 도입 ([package.go](internal/pkg/package.go), [github.go](internal/registry/github.go), [install.go](cmd/install.go), [update.go](cmd/update.go))**
  - 의존성의 깊이 우선 탐색, 설치 순서 정렬, 순환 의존성 검출을 지원합니다.
