# AGENTS.md - ppm 개발 가이드

이 문서는 `ppm (Private Package Manager)` 프로젝트에 참여하는 모든 AI 에이전트 및 개발자를 위한 개발 지침입니다.
전역 규칙(`~/.pi/agent/AGENTS.md`)과 충돌하는 내용이 있으면 이 문서를 우선하되, 이 문서에 없는 항목은 전역 규칙을 따릅니다.

---

## 1. 핵심 개발 철학

- **탈객체지향 & 데이터 중심 설계**:
  - 복잡한 클래스 상속이나 불필요한 계층 구조를 지양합니다.
  - Go의 구조체(`struct`)를 활용해 데이터 스키마와 타입을 명확히 정의하고, 순수 함수 중심으로 로직을 구성합니다.
- **성능 최우선 (Performance First)**:
  - 불필요한 추상화나 메모리 복사, 임시 파일 생성을 최소화합니다.
  - 대용량 다운로드 및 아카이브 처리는 스트리밍 파이프라인(`io.Reader`, `io.Writer`)을 활용합니다. 아카이브 전체를 메모리로 읽는 경로(예: Ed25519 서명 검증)는 선택 기능으로 두고, 기본 설치 경로는 스트리밍을 유지합니다.
- **크로스 플랫폼 지원**:
  - Linux, macOS, Windows 환경을 모두 지원해야 합니다.
  - 경로 구분자(`filepath.Join`), 바이너리 확장자(`platform.ExecutableName`), OS별 표준 설정 경로(`platform.GetPaths`)를 항상 고려합니다.
  - 테스트는 `t.Setenv`로 홈·캐시·설정 경로를 격리하고, OS별 차이(심볼릭 링크, 파일 권한)는 `t.Skip`으로 명시합니다.
- **구조화된 에러**:
  - 무분별한 `panic`을 금지하며, `internal/apperr`의 `AppError`(코드 + 래핑)를 사용합니다.
  - 모든 오류는 문맥을 붙여 반환하고, 사용자에게는 `cmd.PrintError` 경유로 `[CODE] 메시지`를 stderr에 출력합니다.
  - 종료 코드 규칙: `0` 성공, `2` 잘못된 입력(`CodeInvalidInput`), `1` 그 밖의 오류(`cmd.ExitCode`).
- **출력 채널 규칙**:
  - 사람이 읽는 상태·성공·경고·오류 메시지는 `internal/logger`(stderr), 색상·진행 표시는 `internal/ui`를 사용합니다.
  - **stdout은 기계가 읽는 데이터 전용**입니다(`--json` 출력, `ppm package` 가이드, `config show` 전문). 이 경로만 `fmt`/`encoding/json`으로 stdout에 직접 씁니다.
  - 구조화 로그(`logger.Debug`)는 `log/slog` 필드(key-value)를 사용하고, 토큰·비밀값은 절대 로그에 남기지 않습니다.

---

## 2. TDD (테스트 주도 개발) 워크플로우

기능 구현이나 버그 수정 시 테스트를 먼저 작성하거나 함께 작성해 검증합니다.

### 개발 3단계 (Red-Green-Refactor)
1. **Red (실패하는 테스트 작성)**:
   - 요구사항과 입력/출력 인터페이스를 정의하고, 실패하는 단위 테스트(`*_test.go`)를 먼저 작성합니다.
2. **Green (최소 구현으로 통과)**:
   - 테스트를 통과하기 위한 가장 단순하고 직관적인 코드를 구현합니다.
3. **Refactor (리팩토링 & 성능 최적화)**:
   - 성능과 가독성을 개선하고 불필요한 추상화를 제거합니다.
   - 테스트가 계속 통과하는지 확인합니다.

### 테스트 작성 수칙
- **빠르고 독립적인 테스트**:
  - 단위 테스트는 외부 네트워크 요청 없이 밀리초 단위로 빠르게 실행되어야 합니다.
  - 외부 의존성(GitHub API, 아카이브 다운로드 등)은 간단한 Mock 인터페이스(`httptest.Server`, `MockFetcher`, `MockArchiver`)로 격리합니다.
- **환경 및 파일시스템 격리**:
  - 테스트 중 로컬 환경을 오염시키지 않도록 `t.TempDir()` 및 `t.Setenv()`를 사용합니다.
  - 사용자 홈 디렉토리 관련 테스트는 `setupTempHome`/`isolateTestHome` 패턴으로 OS별 환경변수를 임시 디렉토리로 격리합니다.
- **보안 경로는 우선 테스트 대상**:
  - 체크섬·서명 검증, 신뢰 owner 확인, 아카이브 경로 이탈/심볼릭 링크/크기 제한, 자격 증명 파일 권한(`0600`), `--atomic` 롤백은 회귀 테스트를 반드시 둡니다.
- **Table-Driven Tests 활용**:
  - 다양한 엣지 케이스와 오류 케이스는 Go의 표준 Table-Driven 테스트 패턴(`map[string]struct` 또는 슬라이스)을 사용합니다.
- **동시 설치 경로 검증**:
  - `PackageInstaller.Concurrency`로 병렬 설치를 할 때는 실패 목록이 입력 순서를 유지하는지, `--atomic` 롤백이 병렬에서도 복원되는지 테스트로 확인합니다.
- **커버리지 하한**:
  - `task coverage:check`가 전체 커버리지를 65% 이상으로 강제합니다. 테스트를 줄이거나 삭제해 하한이 깨지면 게이트가 실패합니다.
- **검증 없는 테스트 금지**:
  - `t.Skip`은 OS 제약을 문서화할 때만 사용하고, assertion 없는 테스트는 커버리지만 올리고 아무것도 보장하지 않으므로 작성하지 않습니다.
- **경쟁 상태 검증**:
  - 동시성 로직이 포함된 경우 `task test-race`로 데이터 레이스를 사전에 방지합니다.

---

## 3. 프로젝트 구조

```
package_manager/
├── main.go             # 진입점: cmd.Run으로 실행하고 종료 코드를 반환
├── cmd/                # CLI 커맨드 및 플래그 파싱 (github.com/wkqco33/wcli 기반)
│   ├── root.go         # 루트 커맨드, 전역 플래그, 명령 경로 검증, Run/ExitCode/PrintError
│   ├── install.go      # ppm install
│   ├── update.go       # ppm update
│   ├── uninstall.go    # ppm uninstall
│   ├── apps.go         # ppm apps (기본 앱 목록)
│   ├── auth.go         # ppm auth login|status|logout
│   ├── cache.go        # ppm cache list|clean
│   ├── changelog.go    # ppm changelog
│   ├── clean.go        # ppm clean
│   ├── completion.go   # ppm completion
│   ├── config.go       # ppm config show|set
│   ├── confirm.go      # 파괴적 작업 확인(--yes/--no-input/TTY)
│   ├── doctor.go       # ppm doctor, ppm verify
│   ├── info.go         # ppm info
│   ├── init.go         # ppm init
│   ├── list.go         # ppm list
│   ├── lock.go         # ppm lock
│   ├── manifest.go     # ppm manifest validate
│   ├── outdated.go     # ppm outdated
│   ├── package.go      # ppm package (가이드), init|validate
│   ├── package_sign.go # ppm package keygen|sign (Ed25519 서명·체크섬 생성)
│   ├── search.go       # ppm search
│   ├── self_update.go  # ppm self-update
│   └── version.go      # ppm version, --version
├── internal/           # 내부 핵심 패키지
│   ├── app/            # CLI 커맨드와 코어 로직을 잇는 어플리케이션 서비스 계층(설치·제거·업데이트·정리·앱 목록)
│   ├── apperr/         # 구조화된 에러 정의(코드) 및 에러 래핑
│   ├── apps/           # 기본 앱 목록 데이터
│   ├── archive/        # tar.gz, zip, raw binary 스트리밍 압축 해제, 경로/크기 검증, 팩토리
│   ├── auth/           # 토큰 해석 우선순위, credential store(keyring + 0600 파일 fallback), OAuth Device Flow
│   ├── config/         # config.yaml 로딩, 생성, 보안 권한 검증
│   ├── lockfile/       # ppm.lock 파일 관리
│   ├── logger/         # 사용자 메시지(stderr) 및 slog 기반 디버그 로그
│   ├── manifest/       # ppm.json 매니페스트 검증
│   ├── pkg/            # 패키지 모델, 의존성 해석(제약·버전 고정), 설치/제거, 체크섬·서명 검증/생성 핵심 로직
│   ├── platform/       # OS/Arch 감지 및 크로스 플랫폼 표준 경로 계산
│   ├── registry/       # GitHub API 및 외부 레지스트리 메타데이터/다운로드 클라이언트
│   ├── ui/             # CLI 터미널 색상·프로그레스 표시
│   └── version/        # 버전/플랫폼 메타데이터
├── Taskfile.yml        # 빌드, 테스트, 린트, 커버리지 하한 자동화 태스크 정의 (`task verify`가 전체 게이트)
├── go.mod / go.sum     # Go 모듈 의존성 정의
├── config.yaml.example # config.yaml 키 예시
├── README.md           # 프로젝트 소개 및 사용 설명서
├── CONTRIBUTING.md     # 기여 절차
├── PACKAGE_GUIDE.md    # 패키지 배포 가이드 (바이너리에 embed됨)
└── .github/workflows/  # CI(gofmt·vet·test·race·coverage 하한·build) 및 릴리스 워크플로우
```

---

## 4. 빌드 및 검증 커맨드

모든 변경 작업 후에는 아래의 `task` 명령어를 실행하여 코드 품질을 검증해야 합니다.

| 명령어 | 설명 |
| :--- | :--- |
| `task verify` | **전체 검증 게이트** (`fmt:check`, `lint`, `test`, `test-race`, `coverage:check`, `build`) |
| `task test` | 전체 단위 테스트 실행 (`go test -v -count=1 ./...`) |
| `task test-race` | 데이터 경쟁 검출 테스트 (`go test -race -count=1 ./...`) |
| `task lint` | 정적 분석 검사 (`go vet ./...`) |
| `task fmt:check` | `gofmt -l .` 검사 (출력이 있으면 실패) |
| `task fmt` | Go 표준 코드 스타일 포맷팅 (`go fmt ./...`) |
| `task coverage` | 패키지별 테스트 커버리지 확인 |
| `task coverage:check` | 전체 커버리지 하한 검사 (기본 65%, `COVERAGE_MIN`으로 조정) |
| `task build` | 로컬 최적화 바이너리 빌드 (`-s -w` ldflags 적용) |
| `task build-all` | 멀티 플랫폼 바이너리 빌드 (Linux, macOS, Windows) |

- pi 헬퍼가 로드된 세션에서는 `go_validation_bundle`을 우선 사용하고, 호스트 SDK가 없으면 컨테이너 게이트(`container_gate` 또는 `condev-runner`)로 대체합니다.
- 테스트가 0개 실행되거나 전부 skip된 실행은 통과가 아닙니다.

---

## 5. 언어·표기 규칙

- **문서·커밋·릴리스 노트**: 한국어. (`README.md`, `CHANGELOG.md`, `PACKAGE_GUIDE.md`, PR 본문)
- **커밋 메시지**: 영어 Conventional Commits 접두사 + 한국어 본문. 예: `fix(pkg): 서명 검증 후 아카이브 오프셋 복원`
- **코드·식별자·주석·로그 메시지**: 영어. (`logger.Debug`, `internal/pkg`의 `fmt.Errorf`, 테스트 이름과 테스트 주석 포함)
- **CLI 사용자 노출 문자열**: 한국어. (`Short`/`Long` 설명, `logger.Info`/`Success`/`Warn`/`Error`의 사용자 메시지, 도움말, 확인 프롬프트)
- 표기 규칙이 겹치면 "사람이 읽는 CLI 출력은 한국어, 개발자가 읽는 코드·주석·로그는 영어"를 기준으로 판단합니다.

---

## 6. 에이전트 작업 지침

1. **작은 단위로 단계별 진행**:
   - 한 번에 대규모 변경을 하지 않고, 패키지/기능 단위로 나누어 구현 및 검증을 완료합니다.
2. **검증 필수**:
   - 코드 수정을 마친 후에는 `task verify`(또는 `go_validation_bundle`)를 실행해 포맷·린트·테스트·경쟁·빌드를 모두 확인합니다.
   - 검증을 실행하지 않았다면 "완료/수정됨/통과"라고 말하지 않습니다.
3. **파일 크기**:
   - 파일은 책임 단위로 나누고 400~500줄을 넘기기 전에 분리합니다. 예: `internal/registry/`는 `github.go`(클라이언트·HTTP), `github_release.go`(릴리스·검색·태그 조회), `github_assets.go`(asset 선택·사이드카·owner 신뢰), `github_download.go`(다운로드), `internal/pkg/`는 `package.go`(모델·인터페이스·제거·목록), `install.go`(설치 파이프라인), `dependencies.go`(의존성 해석·버전 고정·제약), `verify.go`(체크섬·서명 검증), `sign.go`(서명·체크섬 생성), `sourcebuild.go`(소스 빌드 폴백)로 나뉩니다. 새 기능은 해당 책임 파일에 둡니다.
4. **전역 가변 상태 금지**:
   - 패키지 레벨 `var`로 상태를 두지 않습니다. 의존성은 구조체 필드로 주입하고, 테스트용 대체는 생성자/필드로 전달합니다.
   - 불가피한 전역(`cmd`의 커맨드 등록 변수, `ui.ColorEnabled` 같은 출력 설정)은 새로 만들지 말고 기존 패턴을 따릅니다.
5. **문서 동기화**:
   - CLI 커맨드·플래그·설정 키를 추가/변경하면 `README.md`, `config.yaml.example`, 이 문서를 같은 변경에서 갱신합니다.
   - 릴리스 노트는 `CHANGELOG.md`에 버전·날짜와 함께 추가하고, 버전 번호는 단조 증가를 유지합니다.
6. **일관된 문서화 및 커뮤니케이션**:
   - 모든 문서와 설명은 간결하고 명확한 **한국어**로 작성합니다.
   - 불필요한 수식어나 장황한 설명은 지양하고 핵심 사항만 전달합니다.
