package cmd

import (
	"strings"
	"testing"

	"github.com/wkqco33/package_manager/internal/pkg"
)

func lockedFixture() []*pkg.Package {
	return []*pkg.Package{
		{Name: "owner/app", Version: "v1.0.0", Dependencies: []string{"owner/lib"}},
		{Name: "owner/lib", Version: "v0.2.0"},
		{Name: "owner/other", Version: "v2.0.0"},
	}
}

func TestSelectLockedPackagesIncludesTransitiveDependencies(t *testing.T) {
	selected, err := selectLockedPackages(lockedFixture(), []string{"owner/app"})
	if err != nil {
		t.Fatalf("selectLockedPackages failed: %v", err)
	}
	if len(selected) != 2 || selected[0].Name != "owner/app" || selected[1].Name != "owner/lib" {
		t.Fatalf("selected = %+v, want app and lib", selected)
	}
}

func TestSelectLockedPackagesAcceptsMatchingPin(t *testing.T) {
	selected, err := selectLockedPackages(lockedFixture(), []string{"owner/lib@v0.2.0"})
	if err != nil {
		t.Fatalf("selectLockedPackages failed: %v", err)
	}
	if len(selected) != 1 || selected[0].Version != "v0.2.0" {
		t.Fatalf("selected = %+v, want the locked lib", selected)
	}
}

func TestSelectLockedPackagesRejectsMismatchedPin(t *testing.T) {
	_, err := selectLockedPackages(lockedFixture(), []string{"owner/lib@v9.9.9"})
	if err == nil || !strings.Contains(err.Error(), "v0.2.0") {
		t.Fatalf("error = %v, want the locked version in the message", err)
	}
}

func TestSelectLockedPackagesRejectsUnknownPackage(t *testing.T) {
	if _, err := selectLockedPackages(lockedFixture(), []string{"owner/missing"}); err == nil {
		t.Fatal("expected a missing lockfile entry to be reported")
	}
}
