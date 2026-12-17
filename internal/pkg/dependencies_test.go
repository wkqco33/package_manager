package pkg

import (
	"errors"
	"reflect"
	"testing"
)

type metadataFetcherStub struct {
	packages map[string]*Package
	err      error
	calls    []string
}

func (f *metadataFetcherStub) GetMetadata(name string) (*Package, error) {
	f.calls = append(f.calls, name)
	if f.err != nil {
		return nil, f.err
	}
	return f.packages[name], nil
}

func TestResolveDependenciesOrdersDependenciesAndDeduplicates(t *testing.T) {
	fetcher := &metadataFetcherStub{packages: map[string]*Package{
		"app":    {Name: "app", Dependencies: []string{"shared", "logger"}},
		"worker": {Name: "worker", Dependencies: []string{"shared"}},
		"shared": {Name: "shared"},
		"logger": {Name: "logger", Dependencies: []string{"shared"}},
	}}

	resolved, err := ResolveDependencies([]string{"app", "worker"}, fetcher)
	if err != nil {
		t.Fatalf("ResolveDependencies failed: %v", err)
	}

	got := make([]string, 0, len(resolved))
	for _, p := range resolved {
		got = append(got, p.Name)
	}
	want := []string{"shared", "logger", "app", "worker"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved order = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(fetcher.calls, []string{"app", "shared", "logger", "worker"}) {
		t.Fatalf("metadata calls = %v, want each package once", fetcher.calls)
	}
}

func TestResolveDependenciesRejectsCircularDependency(t *testing.T) {
	fetcher := &metadataFetcherStub{packages: map[string]*Package{
		"a": {Name: "a", Dependencies: []string{"b"}},
		"b": {Name: "b", Dependencies: []string{"a"}},
	}}

	_, err := ResolveDependencies([]string{"a"}, fetcher)
	if err == nil || err.Error() != "circular dependency detected: a" {
		t.Fatalf("error = %v, want circular dependency error", err)
	}
}

func TestResolveDependenciesPropagatesMetadataError(t *testing.T) {
	wantErr := errors.New("registry unavailable")
	fetcher := &metadataFetcherStub{err: wantErr}

	_, err := ResolveDependencies([]string{"app"}, fetcher)
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want wrapped metadata error %v", err, wantErr)
	}
}

func TestResolveDependenciesRejectsNilMetadata(t *testing.T) {
	fetcher := &metadataFetcherStub{packages: map[string]*Package{"app": nil}}

	_, err := ResolveDependencies([]string{"app"}, fetcher)
	if err == nil || err.Error() != "metadata for app is nil" {
		t.Fatalf("error = %v, want nil metadata error", err)
	}
}

type versionedFetcherStub struct {
	metadataFetcherStub
	byVersion map[string]*Package
	pins      []string
	matching  map[string]*Package
}

func (f *versionedFetcherStub) GetMetadataAt(name, version string) (*Package, error) {
	f.pins = append(f.pins, name+"@"+version)
	if p, ok := f.byVersion[name+"@"+version]; ok {
		return p, nil
	}
	return nil, errors.New("release tag not found")
}

func TestResolveDependenciesHonoursPinnedVersion(t *testing.T) {
	fetcher := &versionedFetcherStub{
		metadataFetcherStub: metadataFetcherStub{packages: map[string]*Package{
			"owner/app": {Name: "owner/app", Version: "v2.0.0"},
		}},
		byVersion: map[string]*Package{
			"owner/app@v1.2.3": {Name: "owner/app", Version: "v1.2.3"},
		},
	}

	resolved, err := ResolveDependencies([]string{"owner/app@v1.2.3"}, fetcher)
	if err != nil {
		t.Fatalf("ResolveDependencies failed: %v", err)
	}
	if len(resolved) != 1 || resolved[0].Version != "v1.2.3" {
		t.Fatalf("resolved = %+v, want the pinned v1.2.3", resolved)
	}
	if len(fetcher.calls) != 0 {
		t.Fatalf("latest metadata was fetched despite the pin: %v", fetcher.calls)
	}
}

func TestResolveDependenciesRejectsPinWhenFetcherCannotResolveIt(t *testing.T) {
	fetcher := &metadataFetcherStub{packages: map[string]*Package{"owner/app": {Name: "owner/app", Version: "v1.0.0"}}}

	_, err := ResolveDependencies([]string{"owner/app@v1.0.0"}, fetcher)
	if err == nil {
		t.Fatal("expected a clear error when the registry cannot resolve pins")
	}
}

func TestResolveDependenciesUsesConstraintAwareFetcher(t *testing.T) {
	fetcher := &constraintFetcherStub{
		metadataFetcherStub: metadataFetcherStub{packages: map[string]*Package{
			"app": {Name: "app", Version: "v1.0.0", DependencyConstraints: map[string]string{"lib": "^0.2.0"}},
			"lib": {Name: "lib", Version: "v0.3.0"},
		}},
		matching: map[string]*Package{
			"lib|^0.2.0": {Name: "lib", Version: "v0.2.9"},
		},
	}

	resolved, err := ResolveDependencies([]string{"app"}, fetcher)
	if err != nil {
		t.Fatalf("ResolveDependencies failed: %v", err)
	}
	if len(resolved) != 2 || resolved[0].Name != "lib" || resolved[0].Version != "v0.2.9" {
		t.Fatalf("resolved = %+v, want lib v0.2.9 before app", resolved)
	}
}

type constraintFetcherStub struct {
	metadataFetcherStub
	matching map[string]*Package
}

func (f *constraintFetcherStub) GetMetadataMatching(name, constraint string) (*Package, error) {
	if p, ok := f.matching[name+"|"+constraint]; ok {
		return p, nil
	}
	return nil, errors.New("no release matches")
}

func TestResolveDependenciesRejectsUnsatisfiedConstraintWithoutMatcher(t *testing.T) {
	fetcher := &metadataFetcherStub{packages: map[string]*Package{
		"app": {Name: "app", Version: "v1.0.0", DependencyConstraints: map[string]string{"lib": "^0.2.0"}},
		"lib": {Name: "lib", Version: "v0.3.0"},
	}}

	_, err := ResolveDependencies([]string{"app"}, fetcher)
	if err == nil {
		t.Fatal("expected the constraint violation to be reported")
	}
}

func TestResolveDependenciesRejectsConflictingPins(t *testing.T) {
	fetcher := &versionedFetcherStub{
		byVersion: map[string]*Package{
			"owner/app@v1.0.0": {Name: "owner/app", Version: "v1.0.0"},
			"owner/app@v2.0.0": {Name: "owner/app", Version: "v2.0.0"},
		},
	}

	_, err := ResolveDependencies([]string{"owner/app@v1.0.0", "owner/app@v2.0.0"}, fetcher)
	if err == nil {
		t.Fatal("expected conflicting pin requests to be rejected")
	}
}

func TestSplitSpec(t *testing.T) {
	tests := map[string]struct {
		name, version string
	}{
		"owner/repo":         {name: "owner/repo", version: ""},
		"owner/repo@v1.2.3":  {name: "owner/repo", version: "v1.2.3"},
		" owner/repo@v1.2.3": {name: "owner/repo", version: "v1.2.3"},
		"owner/repo@":        {name: "owner/repo", version: ""},
	}
	for spec, want := range tests {
		name, version := SplitSpec(spec)
		if name != want.name || version != want.version {
			t.Errorf("SplitSpec(%q) = (%q, %q), want (%q, %q)", spec, name, version, want.name, want.version)
		}
	}
}

func TestResolveDependenciesRejectsMatcherThatViolatesConstraint(t *testing.T) {
	fetcher := &violatingMatcherFetcher{packages: map[string]*Package{
		"app": {Name: "app", Version: "v1.0.0", DependencyConstraints: map[string]string{"lib": "^0.2.0"}},
	}}

	_, err := ResolveDependencies([]string{"app"}, fetcher)
	if err == nil {
		t.Fatal("expected a matcher result that violates the constraint to be rejected")
	}
}

type violatingMatcherFetcher struct {
	packages map[string]*Package
}

func (f *violatingMatcherFetcher) GetMetadata(name string) (*Package, error) {
	return f.packages[name], nil
}

func (f *violatingMatcherFetcher) GetMetadataMatching(name, _ string) (*Package, error) {
	return &Package{Name: name, Version: "v0.3.0"}, nil
}

func TestResolveDependenciesRejectsConflictingPinsInOnePackage(t *testing.T) {
	fetcher := &versionedFetcherStub{
		metadataFetcherStub: metadataFetcherStub{packages: map[string]*Package{
			"app": {Name: "app", Version: "v1.0.0", Dependencies: []string{"lib@v1.0.0", "lib@v2.0.0"}},
		}},
		byVersion: map[string]*Package{
			"lib@v1.0.0": {Name: "lib", Version: "v1.0.0"},
			"lib@v2.0.0": {Name: "lib", Version: "v2.0.0"},
		},
	}

	if _, err := ResolveDependencies([]string{"app"}, fetcher); err == nil {
		t.Fatal("expected conflicting dependency pins to be rejected")
	}
}
