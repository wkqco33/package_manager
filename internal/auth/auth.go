// Package auth resolves GitHub credentials and runs the OAuth Device Flow.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/wkqco33/package_manager/internal/platform"
)

const (
	GitHubHost = "github.com"
	// The GitHub OAuth App Client ID is not a secret, so it may be embedded in the binary.
	GitHubClientID = "Ov23liXrOIgHjyvOIMIV"
	keyringService = "ppm/github"
	keyringUser    = "access-token"
)

var (
	deviceCodeURL = "https://github.com/login/device/code"
	tokenURL      = "https://github.com/login/oauth/access_token"
	httpClient    = &http.Client{Timeout: 15 * time.Second}
	commandOutput = func(name string, args ...string) ([]byte, error) {
		return exec.Command(name, args...).Output()
	}
	openBrowser = func(rawURL string) error {
		var name string
		var args []string
		switch runtime.GOOS {
		case "darwin":
			name, args = "open", []string{rawURL}
		case "windows":
			name, args = "rundll32", []string{"url.dll,FileProtocolHandler", rawURL}
		default:
			name, args = "xdg-open", []string{rawURL}
		}
		_, err := commandOutput(name, args...)
		return err
	}
)

type CredentialStore interface {
	Get(service, user string) (string, error)
	Set(service, user, password string) error
	Delete(service, user string) error
}

type keyringStore struct{}

func (keyringStore) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (keyringStore) Set(s, u, p string) error        { return keyring.Set(s, u, p) }
func (keyringStore) Delete(s, u string) error        { return keyring.Delete(s, u) }

// persistentStore keeps the token in the OS keyring and falls back to a 0600
// file when the keyring is unavailable. The keyring and path are fields so the
// fallback can be tested without touching the process-wide keyring.
type persistentStore struct {
	keyring CredentialStore
	path    func() (string, error)
}

func defaultPersistentStore() CredentialStore {
	return persistentStore{keyring: keyringStore{}, path: credentialPath}
}

func (s persistentStore) Get(service, user string) (string, error) {
	if s.keyring != nil {
		if token, err := s.keyring.Get(service, user); err == nil && token != "" {
			return token, nil
		}
	}
	path, err := s.path()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func (s persistentStore) Set(service, user, password string) error {
	if s.keyring != nil {
		if err := s.keyring.Set(service, user, password); err == nil {
			return nil
		}
	}
	path, err := s.path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(password+"\n"), 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

func (s persistentStore) Delete(service, user string) error {
	var keyringErr error
	if s.keyring != nil {
		keyringErr = s.keyring.Delete(service, user)
	}
	path, pathErr := s.path()
	if pathErr != nil {
		return pathErr
	}
	fileErr := os.Remove(path)
	if errors.Is(fileErr, os.ErrNotExist) {
		fileErr = nil
	}
	if fileErr == nil {
		return nil
	}
	if keyringErr != nil && !errors.Is(keyringErr, keyring.ErrNotFound) {
		return keyringErr
	}
	return fileErr
}

func credentialPath() (string, error) {
	paths, err := platform.GetPaths()
	if err != nil {
		return "", err
	}
	return filepath.Join(paths.ConfigDir, "credentials"), nil
}

var store CredentialStore = defaultPersistentStore()

var ErrNotAuthenticated = errors.New("github authentication is not configured")

// ResolveToken looks for credentials in order: explicit token, OS credential store, gh.
func ResolveToken(configToken string) string {
	if token := os.Getenv("PPM_AUTH_TOKEN"); token != "" {
		return token
	}
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		return token
	}
	if configToken != "" {
		return configToken
	}
	if token, err := store.Get(keyringService, keyringUser); err == nil && token != "" {
		return token
	}
	if token, err := tokenFromGitHubCLI(); err == nil {
		return token
	}
	return ""
}

func tokenFromGitHubCLI() (string, error) {
	data, err := commandOutput("gh", "auth", "token", "--hostname", GitHubHost)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", ErrNotAuthenticated
	}
	return token, nil
}

// Login reuses gh auth first and runs the OAuth Device Flow if that fails.
func Login(ctx context.Context, out io.Writer) error {
	return loginWithPollFloor(ctx, out, defaultDevicePollIntervalFloor)
}

// loginWithPollFloor reuses the GitHub CLI session when present and otherwise
// runs the device flow with an explicit polling floor.
func loginWithPollFloor(ctx context.Context, out io.Writer, pollFloor time.Duration) error {
	if _, err := tokenFromGitHubCLI(); err == nil {
		fmt.Fprintln(out, "기존 GitHub CLI 인증을 사용합니다.")
		fmt.Fprintln(out, "ppm은 별도 토큰을 저장하지 않으므로, 이후 명령은 계속 gh 토큰을 사용합니다.")
		return nil
	}
	return deviceLoginWithPollFloor(ctx, out, pollFloor)
}

type deviceResponse struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type tokenResponse struct {
	AccessToken      string `json:"access_token"`
	TokenType        string `json:"token_type"`
	Scope            string `json:"scope"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	Interval         int    `json:"interval"`
}

// defaultDevicePollIntervalFloor is the fallback polling interval when GitHub
// does not send one.
const defaultDevicePollIntervalFloor = 5 * time.Second

func deviceLogin(ctx context.Context, out io.Writer) error {
	return deviceLoginWithPollFloor(ctx, out, defaultDevicePollIntervalFloor)
}

// deviceLoginWithPollFloor runs the device flow with an explicit polling floor so
// tests do not have to wait for the production default.
func deviceLoginWithPollFloor(ctx context.Context, out io.Writer, pollFloor time.Duration) error {
	form := url.Values{"client_id": {GitHubClientID}, "scope": {"repo"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deviceCodeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub device code 요청 실패: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub device code 요청 실패: HTTP %d", resp.StatusCode)
	}
	var device deviceResponse
	if err := json.NewDecoder(resp.Body).Decode(&device); err != nil {
		return fmt.Errorf("device code 응답 해석 실패: %w", err)
	}
	if device.DeviceCode == "" || device.UserCode == "" || device.VerificationURI == "" {
		return errors.New("GitHub device code 응답이 올바르지 않습니다")
	}
	fmt.Fprintf(out, "브라우저에서 %s 를 열고 다음 코드를 입력하세요: %s\n", device.VerificationURI, device.UserCode)
	if device.VerificationURIComplete != "" {
		_ = openBrowser(device.VerificationURIComplete)
	} else {
		_ = openBrowser(device.VerificationURI)
	}

	interval := time.Duration(device.Interval) * time.Second
	if interval <= 0 {
		interval = pollFloor
	}
	deadline := time.NewTimer(time.Duration(device.ExpiresIn) * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("GitHub device 인증 시간이 만료되었습니다")
		case <-time.After(interval):
		}
		form := url.Values{"client_id": {GitHubClientID}, "device_code": {device.DeviceCode}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := httpClient.Do(req)
		if err != nil {
			return fmt.Errorf("GitHub token 요청 실패: %w", err)
		}
		var token tokenResponse
		err = json.NewDecoder(resp.Body).Decode(&token)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("GitHub token 응답 해석 실패: %w", err)
		}
		if token.AccessToken != "" {
			if err := store.Set(keyringService, keyringUser, token.AccessToken); err != nil {
				return fmt.Errorf("인증 토큰을 OS credential store에 저장할 수 없습니다: %w", err)
			}
			fmt.Fprintln(out, "GitHub 로그인이 완료되었습니다.")
			return nil
		}
		switch token.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
		case "access_denied":
			return errors.New("GitHub 인증이 거부되었습니다")
		case "expired_token":
			return errors.New("GitHub device 인증 코드가 만료되었습니다")
		default:
			return fmt.Errorf("GitHub 인증 실패: %s", token.ErrorDescription)
		}
	}
}

func Logout() error {
	err := store.Delete(keyringService, keyringUser)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// Source is a credential resolution candidate and whether it was detected.
type Source struct {
	// Name is the source name shown to the user.
	Name string
	// Detected reports whether a token can be obtained from this source.
	Detected bool
}

// Sources returns credential source candidates in the same order as ResolveToken.
// Multiple sources may be detected at once, and the token actually used comes from
// the first detected source. This explains to the user why a GitHub CLI or
// environment variable token is still used after auth logout.
func Sources(configToken string) []Source {
	sources := []Source{
		{Name: "PPM_AUTH_TOKEN 환경 변수", Detected: os.Getenv("PPM_AUTH_TOKEN") != ""},
		{Name: "GITHUB_TOKEN 환경 변수", Detected: os.Getenv("GITHUB_TOKEN") != ""},
		{Name: "config.yaml auth_token", Detected: configToken != ""},
	}

	storeDetected := false
	if token, err := store.Get(keyringService, keyringUser); err == nil && token != "" {
		storeDetected = true
	}
	sources = append(sources, Source{Name: "ppm credential store", Detected: storeDetected})

	_, cliErr := tokenFromGitHubCLI()
	sources = append(sources, Source{Name: "GitHub CLI (gh)", Detected: cliErr == nil})
	return sources
}

// Status returns the name of the credential source that will actually be used.
func Status(configToken string) (string, error) {
	for _, source := range Sources(configToken) {
		if source.Detected {
			return source.Name, nil
		}
	}
	return "", ErrNotAuthenticated
}
