# ppm (Private Package Manager)

`ppm`은 GitHub 프라이빗 레포지토리에서 바이너리 패키지를 빠르고 효율적으로 관리하기 위한 성능 중심의 패키지 매니저입니다.

## 주요 특징

- **멀티 플랫폼 지원**: Linux, macOS, Windows를 모두 지원하며 각 OS의 표준 경로를 따릅니다.
- **자동 자산 선택**: 현재 OS와 아키텍처(amd64, arm64 등)에 맞는 릴리스 자산을 자동으로 찾아 다운로드합니다.
- **다양한 아카이브 지원**: `.tar.gz`, `.tgz` 및 Windows 자산용 `.zip` 형식을 지원합니다.
- **고성능 스트리밍**: 다운로드와 동시에 압축을 해제하여 속도를 극대화하고 임시 파일 생성을 방지합니다.
- **자동 업데이트 및 버전 관리**: 설치된 패키지들의 메타데이터를 관리하여 최신 버전으로 한 번에 업데이트할 수 있습니다.
- **다중 패키지 병렬 설치**: 여러 개의 패키지를 동시에 설치하여 작업 시간을 단축합니다.
- **최소한의 추상화**: 성능과 직관성을 최우선으로 고려하여 Go로 구현되었습니다.

## 설치

### curl 설치 스크립트 (Linux/macOS)

지원되는 Linux 또는 macOS에서는 저장소에 포함된 설치 스크립트를 사용할 수 있습니다. 스크립트는 운영체제와 아키텍처를 감지하고, Release asset과 SHA-256 checksum을 다운로드한 뒤 검증을 통과한 바이너리만 `~/.local/bin/ppm`에 설치합니다.

```bash
curl --fail --silent --show-error --location --proto '=https' --tlsv1.2 \
  https://raw.githubusercontent.com/wkqco33/package_manager/master/install.sh \
  -o /tmp/ppm-install.sh
sh /tmp/ppm-install.sh
rm /tmp/ppm-install.sh
```

스크립트를 실행하기 전에 내용을 검토하는 것을 권장합니다. 특정 버전을 설치하거나 경로를 변경할 수도 있습니다.

```bash
# 위의 다운로드 명령을 다시 실행한 뒤
PPM_VERSION=v1.0.0 PPM_INSTALL_DIR="$HOME/.local/bin" sh /tmp/ppm-install.sh
```

Windows 사용자는 [Releases](https://github.com/wkqco33/package_manager/releases)에서 `.zip` asset을 직접 다운로드하세요.

### GitHub Release에서 직접 설치

[Releases](https://github.com/wkqco33/package_manager/releases)에서 운영체제와 CPU 아키텍처에 맞는 아카이브를 다운로드하세요.

```bash
# Linux amd64 예시
curl -LO https://github.com/wkqco33/package_manager/releases/latest/download/ppm_linux_amd64.tar.gz
curl -LO https://github.com/wkqco33/package_manager/releases/latest/download/ppm_linux_amd64.tar.gz.sha256
sha256sum -c ppm_linux_amd64.tar.gz.sha256
tar -xzf ppm_linux_amd64.tar.gz
install -Dm755 ppm ~/.local/bin/ppm
```

Windows와 macOS 사용자는 Releases 페이지에서 해당 플랫폼의 파일을 선택하고, 함께 제공되는 `.sha256` 파일로 다운로드 무결성을 확인하세요.

### 소스에서 빌드

[Task](https://taskfile.dev)(go-task)를 사용하여 모든 OS(Windows/macOS/Linux)에서 빌드할 수 있습니다.

먼저 Task를 설치합니다. (자세한 방법: <https://taskfile.dev/installation>)

```bash
go install github.com/go-task/task/v3/cmd/task@latest
```

### 빌드 및 설치

```bash
# 최적화된 바이너리 빌드 후 로컬 경로(~/.local/bin)에 설치
task install

# 로컬 빌드만 수행
task build

# 모든 플랫폼용 바이너리 빌드 (Linux, macOS, Windows)
task build-all
```

## 삭제 방법

설치된 바이너리를 시스템에서 제거하려면 다음 명령을 실행합니다.

```bash
# 로컬 경로에서 바이너리 삭제
task uninstall
```

## 사용 방법

### 1. 초기화 (Initialize)

플랫폼별 표준 경로에 설정 파일과 디렉토리를 생성합니다.

```bash
ppm init
```

- **Linux**: `~/.config/ppm`
- **macOS**: `~/Library/Application Support/ppm`
- **Windows**: `%AppData%\ppm`

경로는 환경 변수로 재정의할 수 있습니다. `PPM_CONFIG_DIR`, `PPM_CACHE_DIR`,
`PPM_INSTALL_DIR`은 각각 설정·캐시·실행 파일 경로를 직접 지정하며, Unix 계열에서는
`XDG_CONFIG_HOME`과 `XDG_CACHE_HOME` 아래에 `ppm`을 붙인 경로도 지원합니다.

### 2. 패키지 설치

프라이빗 레포지토리에서 현재 시스템에 맞는 바이너리를 설치합니다. GitHub Release가 없으면 최신 태그로 조회하며, 기본적으로는 사전 빌드된 바이너리 asset만 설치합니다.

소스 아카이브를 로컬에서 빌드해야 하는 신뢰할 수 있는 저장소는 명시적으로 다음 옵션을 사용하세요.

```bash
ppm install --from-source owner/repo
```

`--from-source`는 다운로드한 소스에서 로컬 `go build`를 실행하므로 신뢰할 수 있는 저장소에만 사용해야 합니다.

릴리스에 현재 플랫폼용 바이너리 asset이 없으면 설치는 `ARCHIVE_ERROR`로 중단되며, 감지된 플랫폼과 릴리스에
존재하는 asset 목록을 함께 안내합니다. 이는 인증 문제가 아니므로 asset이 추가된 릴리스를 기다리거나
신뢰할 수 있는 저장소에 한해 `--from-source`를 사용하세요.

```bash
ppm install owner/repo1 owner/repo2
ppm install owner/repo@v1.2.3          # 특정 릴리스 태그로 고정 설치
ppm install owner/repo1 owner/repo2 --concurrency 4  # 동시에 내려받을 패키지 수 (기본값 4)
```

- `owner/repo@v1.2.3`처럼 `@태그`를 붙이면 최신 릴리스 대신 해당 릴리스에서 에셋·체크섬·서명을 조회합니다.
- 의존성 제약(패키지 `ppm.json`의 `dependencies` 맵, 예: `{"owner/lib": "^0.2.0"}`)은 제약을 만족하는 **가장 높은 릴리스**를 선택합니다. 최신 릴리스가 `v0.3.0`이어도 `^0.2.0` 제약이면 `v0.2.x` 중 최신을 고릅니다. 릴리스 목록 조회가 실패하면 최신 릴리스를 조회한 뒤 제약을 검증해, 제약을 어기는 버전은 설치하지 않습니다.
- `--locked`와 함께 `@태그`를 지정하면 `ppm.lock`의 버전과 일치할 때만 설치합니다.

### 3. 패키지 목록 및 정보 확인

설치된 패키지의 버전과 상세 정보를 확인합니다.

`ppm apps`는 ppm으로 설치 가능한 기본 앱 패키지 목록을 소개합니다. 각 앱의 설명과 홈페이지를 보여주며, 이미 설치된 앱은 `설치됨`으로 표시됩니다. `--json` 플래그로 자동화에 활용할 수 있습니다.

```bash
ppm list   # 설치된 패키지 및 버전 확인
ppm apps   # ppm으로 설치 가능한 기본 앱 패키지 소개
ppm list --json   # 자동화용 JSON 출력
ppm apps --json   # 기본 앱 목록을 JSON으로 출력 (설치 상태 포함)
ppm info owner/repo  # 원격 레지스트리의 패키지 상세 정보 확인
ppm info owner/repo --json
ppm info owner/repo@v1.2.3  # 특정 릴리스 태그 정보 조회
ppm search port   # GitHub 패키지 저장소 검색
ppm search port --json
ppm doctor         # 설정·경로·권한·설치 상태 진단
ppm doctor --fix   # 누락된 디렉터리 생성 + config.yaml/credentials 권한 0600 조정
ppm verify         # 설치된 패키지와 바이너리 검증
ppm completion bash # Bash 자동완성 스크립트 생성
```

### 4. 패키지 업데이트

설치된 패키지를 최신 버전으로 업데이트합니다. 인자가 없으면 모든 패키지를 업데이트합니다.

```bash
ppm update          # 모든 패키지 업데이트
ppm update owner/repo  # 특정 패키지만 업데이트
ppm update --check      # 업데이트 없이 변경 가능 버전 확인
ppm outdated            # 업데이트 가능한 패키지 목록
ppm changelog owner/repo # 최신 릴리스 노트 확인
ppm lock owner/repo    # 버전과 의존성을 ppm.lock에 기록
ppm lock --verify      # ppm.lock 항목을 레지스트리의 해당 태그 메타데이터와 대조
ppm install --locked owner/repo  # lockfile 기준으로 설치
ppm install --locked --offline owner/repo  # 캐시에서만 설치
ppm install --atomic owner/repo1 owner/repo2  # 전체 성공 시에만 변경
ppm manifest validate   # ppm.json 검증
```

### 5. 패키지 삭제

설치된 패키지와 바이너리를 제거합니다.

```bash
ppm uninstall owner/repo1 repo2

# 파괴적 작업은 기본적으로 TTY 확인이 필요합니다.
ppm uninstall --yes owner/repo1
ppm clean --all --force
ppm self-update --yes

# --no-input 또는 비TTY에서는 --yes/--force가 없으면 작업이 거부됩니다.
ppm --no-input clean --all --yes

# 설치 계획만 확인 (실제 변경 없음)
ppm install --dry-run owner/repo

# ppm 자신을 최신 GitHub Release로 업데이트
ppm self-update

# 다운로드 캐시 관리
ppm cache list
ppm cache clean                          # 전체 삭제
ppm cache clean --older-than 168h        # 7일 넘은 파일만 삭제
ppm cache clean --max-size 500MB         # 총 크기가 상한을 넘으면 오래된 파일부터 삭제
```

### 6. 패키지 개발 및 가이드 확인

패키지 배포 가이드를 확인하거나 프로젝트에 `ppm.json` 매니페스트를 생성합니다.

```bash
ppm package              # 패키지 등록 및 배포 가이드(PACKAGE_GUIDE.md) 확인
ppm package init         # 현재 디렉토리에 ppm.json 매니페스트 생성
ppm package init ./path --bin-name my-app # 특정 경로 및 바이너리명 지정 생성
ppm package validate     # ppm.json 매니페스트 유효성 검증
ppm package keygen       # Ed25519 서명 키 쌍 생성 (ppm-signing.key 0600 + 공개키 출력)
ppm package keygen --out ci.key --force    # 다른 경로/덮어쓰기 (심볼릭 링크는 거부)
ppm package sign dist/*.tar.gz --key ci.key  # .sha256 / .sig 생성 (-k/--key)
```

`ppm package keygen`은 개인키를 `ppm-signing.key`(기본값, 권한 `0600`)에 저장하고 `signature_public_key`에
넣을 공개키(base64)를 출력합니다. `ppm package sign`은 각 아카이브 옆에 `{아카이브}.sha256`과
`{아카이브}.sig`를 만들어 GitHub Release에 함께 업로드하면 `require_checksum`·`require_signature` 검증에 사용됩니다.
개인키 파일은 저장소에 커밋하지 말고 CI 시크릿으로 보관하세요.

## 설정 상세 (`config.yaml`)

설정 파일은 `ppm init`으로 생성할 수 있으며, 커맨드로 조회하거나 변경할 수도 있습니다.
모든 키의 예시는 [config.yaml.example](config.yaml.example)에서 확인할 수 있습니다.

```bash
# 현재 설정 확인 (auth_token은 보안을 위해 마스킹되어 출력됩니다)
ppm config show

# 권장: GitHub 로그인 (gh가 있으면 기존 gh 인증을 재사용하고,
# 없거나 로그인되지 않았으면 OAuth Device Flow를 사용합니다)
ppm auth login
ppm auth status
ppm auth logout

# 설정 변경
ppm config set registry_url https://api.github.com
ppm config set auth_token <your-personal-access-token> # 호환성 유지, 셸 기록 노출 경고
printf '%s\n' "$GITHUB_TOKEN" | ppm config set auth_token --password-stdin
ppm config set auth_token --password-file "$HOME/.config/ppm/token"
ppm config set install_path ~/.local/bin
ppm config set require_checksum true
ppm config set require_signature true
ppm config set signature_public_key <base64-ed25519-public-key>
ppm config set registries "https://mirror.example.com,https://backup.example.com"
ppm config set trusted_owners "wkqco33, partner"
```

`ppm config set`은 설정 파일이 아직 없으면 기본 설정을 생성한 뒤 지정한 값을 저장합니다.
또한 `ppm config set`은 `config.yaml`에 실제로 저장된 값만 유지하며, 환경 변수·credential store·`gh`에서
해석된 토큰을 파일에 기록하지 않습니다.

- `registry_url`: 기본 레지스트리 API URL (기본값: `https://api.github.com`).
- `registries`: 기본 레지스트리 실패 시 순서대로 시도할 mirror API URL 목록입니다. 마지막에는 GitHub 공개 API가 자동으로 시도됩니다.
- `auth_token`: 기존 호환성을 위한 GitHub Personal Access Token (PAT)
- GitHub 인증은 `ppm auth login`을 권장합니다. `gh`가 설치되어 로그인되어 있으면 `gh auth token`을 재사용하고, 그렇지 않으면 GitHub OAuth Device Flow로 로그인합니다.
- Device Flow 토큰은 운영체제 credential store에 저장하며, credential store를 사용할 수 없는 환경에서는 권한 `0600`의 설정 디렉터리 `credentials` 파일을 fallback으로 사용합니다.
- `require_checksum`: Release의 `.sha256` 또는 `.sha256sum` asset을 필수로 검증합니다. 기본값은 `false`입니다.
- `require_signature`: Release의 `.sig` 또는 `.asc` asset을 필수로 검증합니다. 기본값은 `false`입니다.
- `signature_public_key`: 서명 검증에 사용할 Ed25519 공개키(base64). `require_signature` 또는 서명 asset이 있는 패키지 설치에 필요합니다.
- `install_path`: 바이너리가 설치될 경로 (기본값: `~/.local/bin` 또는 Windows 사용자 홈 `.local\bin`)

모든 키(`registry_url`, `registries`, `trusted_owners`, `require_checksum`, `require_signature`,
`signature_public_key`, `auth_token`, `install_path`)를 `ppm config set`으로 변경할 수 있습니다.
목록 키(`registries`, `trusted_owners`)는 쉼표로 구분하며 빈 값을 주면 목록을 비웁니다.
`signature_public_key`는 Ed25519 공개키(base64)만 허용하고, `require_*` 키는 `true`/`false`만 허용합니다(대소문자 무시).
키 이름과 예시는 [config.yaml.example](config.yaml.example)에 있습니다.

### 인증 소스 우선순위와 `ppm auth logout`

`ppm`은 다음 순서로 토큰을 찾으며, **첫 번째로 감지된 소스만** 사용합니다.

1. `PPM_AUTH_TOKEN` 환경 변수
2. `GITHUB_TOKEN` 환경 변수
3. `config.yaml`의 `auth_token`
4. `ppm` OS credential store (`ppm auth login`의 Device Flow 토큰)
5. GitHub CLI (`gh auth token`)

`ppm auth status`는 현재 사용 중인 소스와 함께 각 후보 소스의 감지 여부를 모두 보여줍니다.

```
GitHub 로그인 상태: GitHub CLI (gh)
인증 소스 확인 (우선순위 순, 첫 번째 감지된 소스를 사용):
  - PPM_AUTH_TOKEN 환경 변수: 미설정
  - GITHUB_TOKEN 환경 변수: 미설정
  - config.yaml auth_token: 미설정
  - ppm credential store: 미설정
  - GitHub CLI (gh): 감지됨
```

`ppm auth logout`은 **`ppm`이 저장한 정보만** 삭제합니다. 환경 변수 토큰과 `gh` 인증은 그대로 남으므로,
해당 소스가 감지되면 명령은 계속 그 토큰을 사용합니다. 완전히 로그아웃하려면 함께 안내되는
`gh auth logout --hostname github.com` 또는 `unset`을 실행하세요.

설정 파일에는 GitHub Personal Access Token이 저장되므로 파일 권한을 다른 사용자에게 공개하지 마세요. `ppm config show`는 토큰을 마스킹해서 출력합니다.

`--password-stdin`과 `--password-file`은 토큰을 positional argument로 전달하지 않아
셸 history 및 프로세스 목록 노출을 줄입니다.

## 아카이브·네트워크 동작 참고

- tar 아카이브의 심볼릭 링크 항목은 Windows에서 생성할 수 없으므로 경고를 남기고 건너뜁니다. 실행 파일 자체가 심볼릭 링크 항목인 패키지는 Windows에서 링크 단계에서 실패하므로 심볼릭 링크 없이 패키징하세요.
- 레지스트리 API가 `429`/`5xx`를 반환하면 `Retry-After`(최대 30초) 또는 지수 백오프로 최대 3회 시도(2회 재시도)합니다. 자산 다운로드는 자체 재시도 루프를 사용해 중첩 재시도하지 않습니다.
- `ppm lock --verify`는 각 항목의 태그를 다시 조회해 체크섬이 다르면 실패하고, lock에 체크섬이 없으면 경고합니다.
- 서명 검증은 아카이브 전체 내용을 대상으로 합니다. Linux/macOS/BSD에서는 파일을 읽기 전용으로 메모리 매핑해 힙 복사 없이 검증하고, 그 밖의 플랫폼은 파일 크기만큼 한 번에 읽습니다.

## 개발

```bash
task verify     # 전체 게이트: fmt:check, go vet, test, test-race, coverage:check, build
task test       # 전체 테스트
task test-race  # race detector 포함 테스트
task lint       # go vet
task fmt:check  # gofmt 적용이 필요한 파일 검사
task coverage   # 패키지별 커버리지
task coverage:check  # 전체 커버리지 하한(기본 65%, COVERAGE_MIN으로 조정) 검사
task build      # 로컬 빌드
```

검증 규칙과 코드 스타일은 [AGENTS.md](AGENTS.md), 기여 절차는 [CONTRIBUTING.md](CONTRIBUTING.md)를 참고하세요.

## 라이선스

이 프로젝트는 [MIT License](LICENSE)로 배포됩니다.
