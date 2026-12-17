package apperr

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrorCodeStrings(t *testing.T) {
	tests := map[ErrorCode]string{
		CodeUnknown:      "UNKNOWN_ERROR",
		CodeConfig:       "CONFIG_ERROR",
		CodeRegistry:     "REGISTRY_ERROR",
		CodeNetwork:      "NETWORK_ERROR",
		CodeArchive:      "ARCHIVE_ERROR",
		CodeFileSystem:   "FS_ERROR",
		CodeInvalidInput: "INVALID_INPUT",
		ErrorCode(99):    "UNKNOWN_ERROR",
	}

	for code, want := range tests {
		if got := code.String(); got != want {
			t.Errorf("ErrorCode(%d).String() = %q, want %q", int(code), got, want)
		}
	}
}

func TestNewErrorHasNoCause(t *testing.T) {
	err := New(CodeConfig, "missing %s", "auth_token")

	if got, want := err.Error(), "[CONFIG_ERROR] missing auth_token"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if err.Unwrap() != nil {
		t.Fatalf("Unwrap() = %v, want nil", err.Unwrap())
	}
}

func TestWrapErrorIncludesCause(t *testing.T) {
	cause := errors.New("dial tcp: connection refused")
	err := Wrap(CodeNetwork, cause, "download of %s failed", "owner/repo")

	if got, want := err.Error(), "[NETWORK_ERROR] download of owner/repo failed: dial tcp: connection refused"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, cause) {
		t.Fatal("errors.Is() did not reach the wrapped cause")
	}
	if unwrapped := err.Unwrap(); unwrapped != cause {
		t.Fatalf("Unwrap() = %v, want the original cause", unwrapped)
	}
}

func TestWrapSurvivesOuterWrapping(t *testing.T) {
	inner := Wrap(CodeInvalidInput, errors.New("bad value"), "invalid flag")
	outer := fmt.Errorf("execute ppm command: %w", inner)

	var target *AppError
	if !errors.As(outer, &target) {
		t.Fatal("errors.As() did not find the AppError through the outer wrap")
	}
	if target.Code != CodeInvalidInput {
		t.Fatalf("Code = %v, want %v", target.Code, CodeInvalidInput)
	}
	if target.Message != "invalid flag" {
		t.Fatalf("Message = %q, want %q", target.Message, "invalid flag")
	}
}
